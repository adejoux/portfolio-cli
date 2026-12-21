package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	"github.com/adejoux/portfolio-cli/internal/template"
)

type Service struct {
	repo       *markdown.Repository
	projects   *markdown.ProjectRepository
	milestones *markdown.MilestoneRepository
	renderer   *template.Renderer
}

// New keeps the milestone repository optional so existing CLI/TUI construction
// remains source-compatible. Server CRUD passes it explicitly.
func New(repo *markdown.Repository, projects *markdown.ProjectRepository, renderer *template.Renderer, milestoneRepos ...*markdown.MilestoneRepository) *Service {
	var milestones *markdown.MilestoneRepository
	if len(milestoneRepos) > 0 {
		milestones = milestoneRepos[0]
	}
	return &Service{repo: repo, projects: projects, milestones: milestones, renderer: renderer}
}

func (s *Service) milestoneRepository() (*markdown.MilestoneRepository, error) {
	if s.milestones == nil {
		return nil, errors.New("milestone repository is not configured")
	}
	return s.milestones, nil
}

var slugRx = regexp.MustCompile(`[^a-z0-9]+`)

// identifierRx accepts the identifiers users may choose explicitly (project
// IDs, milestone IDs and slugs). They become file names and cross-references,
// so path separators, leading dots and whitespace are rejected.
var identifierRx = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// ValidateAgentsFile checks a project's authoring agents_file setting: a
// relative Markdown path that stays inside the project workspace.
func ValidateAgentsFile(path string) error {
	if path == "" {
		return nil
	}
	clean := filepath.ToSlash(filepath.Clean(path))
	if filepath.IsAbs(path) || clean == ".." || strings.HasPrefix(clean, "../") ||
		!strings.EqualFold(filepath.Ext(clean), ".md") {
		return fmt.Errorf("invalid agents file %q: use a relative Markdown (.md) path inside the workspace", path)
	}
	return nil
}

// ValidateIdentifier reports whether value is usable as an explicit project
// ID, milestone ID or milestone slug.
func ValidateIdentifier(kind, value string) error {
	if !identifierRx.MatchString(value) {
		return fmt.Errorf("invalid %s %q: use letters, digits, '.', '_' or '-', starting with a letter or digit", kind, value)
	}
	return nil
}

func Slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugRx.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}
func newID(kind domain.Kind) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	prefix := "iss"
	if kind == domain.KindEpic {
		prefix = "epc"
	}
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(b))
}

func NewMilestoneID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return fmt.Sprintf("mil_%s", hex.EncodeToString(b))
}

type CreateInput struct {
	Kind                                                     domain.Kind
	Title, Project, Parent, Milestone, Template, Description string
	Status                                                   string
	Weight                                                   *int
	Labels                                                   []string
	Assignees                                                []string
	DependsOn                                                []string
}

func (s *Service) Create(in CreateInput) (*domain.WorkItem, error) {
	if err := validateWeight(in.Weight); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	templateName := in.Template

	switch in.Kind {
	case domain.KindIssue:
		if strings.TrimSpace(in.Project) == "" {
			return nil, errors.New("issues require a project")
		}
		project, err := s.projects.Find(in.Project)
		if err != nil {
			return nil, err
		}
		in.Project = project.ID
		if templateName == "" {
			templateName = project.Defaults.IssueTemplate
		}
		in.Labels = mergeStrings(project.Defaults.Labels, in.Labels)
		in.Assignees = mergeStrings(project.Defaults.Assignees, in.Assignees)
	case domain.KindEpic:
		if strings.TrimSpace(in.Project) != "" {
			return nil, errors.New("epics are global and cannot reference a project")
		}
	}
	if templateName == "" {
		templateName = s.renderer.DefaultTemplate(in.Kind)
	}
	parent, err := s.ResolveParent("", in.Parent)
	if err != nil {
		return nil, err
	}
	id := newID(in.Kind)
	slug, err := s.freeSlug(in.Kind, in.Title, id)
	if err != nil {
		return nil, err
	}
	item := &domain.WorkItem{
		ID: id, Slug: slug, Kind: in.Kind, Title: in.Title,
		Project: in.Project, Parent: parent, Milestone: in.Milestone,
		Template: templateName, Labels: in.Labels, Assignees: in.Assignees,
		DependsOn: in.DependsOn, Weight: cloneInt(in.Weight), State: "open", CreatedAt: now, UpdatedAt: now,
		Description: in.Description,
	}
	if in.Kind == domain.KindIssue {
		item.Status = strings.TrimSpace(in.Status)
		if item.Status == "" {
			item.Status = "To do"
		}
	}
	if item.Description == "" && item.Template != "" {
		d, err := s.renderer.Render(item)
		if err != nil {
			return nil, err
		}
		item.Description = d
	}
	if err := s.repo.Save(item); err != nil {
		return nil, err
	}
	return item, nil
}
func (s *Service) List(kind domain.Kind) ([]*domain.WorkItem, error) { return s.repo.List(kind) }
func (s *Service) Close(kind domain.Kind, ref string) (*domain.WorkItem, error) {
	item, err := s.repo.Find(kind, ref)
	if err != nil {
		return nil, err
	}
	item.State = "closed"
	item.UpdatedAt = time.Now().UTC()
	return item, s.repo.Save(item)
}

func (s *Service) IssuesByEpic(ref string) (*domain.WorkItem, []*domain.WorkItem, error) {
	epic, err := s.repo.Find(domain.KindEpic, ref)
	if err != nil {
		return nil, nil, err
	}
	issues, err := s.repo.List(domain.KindIssue)
	if err != nil {
		return nil, nil, err
	}
	children := make([]*domain.WorkItem, 0)
	for _, issue := range issues {
		parent := strings.TrimSpace(issue.Parent)
		if parent == epic.ID || parent == epic.Slug {
			children = append(children, issue)
		}
	}
	return epic, children, nil
}

type UpdateWorkItemInput struct {
	Title       *string
	Project     *string
	Parent      *string
	Milestone   *string
	Description *string
	State       *string
	Status      *string
	Weight      *int
	WeightSet   bool
	Labels      *[]string
	Assignees   *[]string
	DependsOn   *[]string
}

func (s *Service) UpdateWorkItem(kind domain.Kind, ref string, in UpdateWorkItemInput) (*domain.WorkItem, error) {
	item, err := s.repo.Find(kind, ref)
	if err != nil {
		return nil, err
	}

	// Checked before the rename below, which already writes the item. An
	// unchanged parent is kept as is, even when it is broken.
	var parent *string
	if in.Parent != nil && strings.TrimSpace(*in.Parent) != strings.TrimSpace(item.Parent) {
		resolved, err := s.ResolveParent(item.ID, *in.Parent)
		if err != nil {
			return nil, err
		}
		parent = &resolved
	}

	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return nil, errors.New("title cannot be empty")
		}
		if title != item.Title {
			renamed, err := s.RenameWorkItem(kind, item.ID, title)
			if err != nil {
				return nil, err
			}
			item = renamed.Item
		}
	}

	if in.Project != nil {
		projectRef := strings.TrimSpace(*in.Project)
		if kind == domain.KindEpic && projectRef != "" {
			return nil, errors.New("epics are global and cannot reference a project")
		}
		if kind == domain.KindIssue {
			if projectRef == "" {
				return nil, errors.New("issues require a project")
			}
			project, err := s.projects.Find(projectRef)
			if err != nil {
				return nil, err
			}
			item.Project = project.ID
		}
	}
	if parent != nil {
		item.Parent = *parent
	}
	if in.Milestone != nil {
		item.Milestone = strings.TrimSpace(*in.Milestone)
	}
	if in.Description != nil {
		item.Description = *in.Description
	}
	if in.State != nil {
		state := strings.ToLower(strings.TrimSpace(*in.State))
		if state != "open" && state != "closed" {
			return nil, fmt.Errorf("unsupported state %q: expected open or closed", *in.State)
		}
		item.State = state
	}
	if in.Status != nil {
		if kind != domain.KindIssue && strings.TrimSpace(*in.Status) != "" {
			return nil, errors.New("status is only supported on issues")
		}
		item.Status = strings.TrimSpace(*in.Status)
	}
	if in.WeightSet {
		if err := validateWeight(in.Weight); err != nil {
			return nil, err
		}
		item.Weight = cloneInt(in.Weight)
	}
	if in.Labels != nil {
		item.Labels = append([]string(nil), (*in.Labels)...)
	}
	if in.Assignees != nil {
		item.Assignees = append([]string(nil), (*in.Assignees)...)
	}
	if in.DependsOn != nil {
		item.DependsOn = append([]string(nil), (*in.DependsOn)...)
	}

	item.UpdatedAt = time.Now().UTC()
	if err := s.repo.Save(item); err != nil {
		return nil, err
	}
	return item, nil
}

func validateWeight(weight *int) error {
	if weight != nil && *weight < 0 {
		return errors.New("weight must be zero or greater")
	}
	return nil
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

type CreateProjectInput struct {
	ID, Name, Description, Remote, GitLabPath, IssueTemplate string
	Workspace, AgentsFile, AuthoringRef                      string
	Labels, Owners, Assignees                                []string
}

func (s *Service) CreateProject(in CreateProjectInput) (*domain.Project, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, errors.New("project name is required")
	}
	if strings.TrimSpace(in.ID) == "" {
		in.ID = Slug(in.Name)
	}
	if in.ID == "" {
		return nil, errors.New("project id is required")
	}
	if err := ValidateIdentifier("project id", in.ID); err != nil {
		return nil, err
	}
	if err := ValidateAgentsFile(strings.TrimSpace(in.AgentsFile)); err != nil {
		return nil, err
	}
	if existing, err := s.projects.Find(in.ID); err == nil && existing != nil {
		return nil, fmt.Errorf("project %q already exists", in.ID)
	}
	now := time.Now().UTC()
	project := &domain.Project{
		ID: in.ID, Name: in.Name, Description: in.Description,
		GitLab: domain.ProjectGitLab{Remote: strings.TrimSpace(in.Remote), Path: strings.TrimSpace(in.GitLabPath)},
		Defaults: domain.ProjectDefaults{
			IssueTemplate: strings.TrimSpace(in.IssueTemplate),
			Labels:        append([]string(nil), in.Labels...),
			Assignees:     append([]string(nil), in.Assignees...),
		},
		Owners:    append([]string(nil), in.Owners...),
		Authoring: domain.ProjectAuthoring{Workspace: strings.TrimSpace(in.Workspace), AgentsFile: strings.TrimSpace(in.AgentsFile), Ref: strings.TrimSpace(in.AuthoringRef)},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.projects.Save(project); err != nil {
		return nil, err
	}
	return project, nil
}

type UpdateProjectInput struct {
	Name          *string
	Description   *string
	Remote        *string
	GitLabPath    *string
	IssueTemplate *string
	Labels        *[]string
	Owners        *[]string
	Assignees     *[]string
	Workspace     *string
	AgentsFile    *string
	AuthoringRef  *string
}

func (s *Service) UpdateProject(ref string, in UpdateProjectInput) (*domain.Project, error) {
	project, err := s.projects.Find(ref)
	if err != nil {
		return nil, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return nil, errors.New("project name cannot be empty")
		}
		if !strings.EqualFold(name, project.Name) {
			renamed, _, err := s.RenameProject(project.ID, name)
			if err != nil {
				return nil, err
			}
			project = renamed
		}
	}
	if in.Description != nil {
		project.Description = *in.Description
	}
	if in.Remote != nil {
		project.GitLab.Remote = strings.TrimSpace(*in.Remote)
	}
	if in.GitLabPath != nil {
		project.GitLab.Path = strings.TrimSpace(*in.GitLabPath)
	}
	if in.IssueTemplate != nil {
		project.Defaults.IssueTemplate = strings.TrimSpace(*in.IssueTemplate)
	}
	if in.Workspace != nil {
		project.Authoring.Workspace = strings.TrimSpace(*in.Workspace)
	}
	if in.AgentsFile != nil {
		if err := ValidateAgentsFile(strings.TrimSpace(*in.AgentsFile)); err != nil {
			return nil, err
		}
		project.Authoring.AgentsFile = strings.TrimSpace(*in.AgentsFile)
	}
	if in.AuthoringRef != nil {
		project.Authoring.Ref = strings.TrimSpace(*in.AuthoringRef)
	}
	if in.Labels != nil {
		project.Defaults.Labels = append([]string(nil), (*in.Labels)...)
	}
	if in.Assignees != nil {
		project.Defaults.Assignees = append([]string(nil), (*in.Assignees)...)
	}
	if in.Owners != nil {
		project.Owners = append([]string(nil), (*in.Owners)...)
	}
	project.UpdatedAt = time.Now().UTC()
	if err := s.projects.Save(project); err != nil {
		return nil, err
	}
	return project, nil
}

func (s *Service) DeleteProject(ref string) (*domain.Project, error) {
	project, err := s.projects.Find(ref)
	if err != nil {
		return nil, err
	}
	issues, err := s.repo.List(domain.KindIssue)
	if err != nil {
		return nil, err
	}
	usedBy := 0
	for _, issue := range issues {
		if issue.Project == project.ID || strings.EqualFold(issue.Project, project.Name) {
			usedBy++
		}
	}
	if usedBy > 0 {
		return nil, fmt.Errorf("project %q is in use by %d issue(s); move or delete those issues first", project.ID, usedBy)
	}
	return s.projects.Delete(project.ID)
}

type CreateMilestoneInput struct {
	ID          string
	Slug        string
	Title       string
	State       string
	StartDate   string
	DueDate     string
	Description string
}

type UpdateMilestoneInput struct {
	Slug        *string
	Title       *string
	State       *string
	StartDate   *string
	DueDate     *string
	Description *string
}

func normalizeMilestoneState(raw string) (string, error) {
	state := strings.ToLower(strings.TrimSpace(raw))
	switch state {
	case "", "active", "open", "opened":
		return "active", nil
	case "closed":
		return "closed", nil
	default:
		return "", fmt.Errorf("unsupported milestone state %q: expected active or closed", raw)
	}
}

func validateMilestoneDates(startDate, dueDate string) error {
	startDate = strings.TrimSpace(startDate)
	dueDate = strings.TrimSpace(dueDate)
	var start, due time.Time
	var err error
	if startDate != "" {
		start, err = time.Parse("2006-01-02", startDate)
		if err != nil {
			return fmt.Errorf("start date must use YYYY-MM-DD")
		}
	}
	if dueDate != "" {
		due, err = time.Parse("2006-01-02", dueDate)
		if err != nil {
			return fmt.Errorf("due date must use YYYY-MM-DD")
		}
	}
	if !start.IsZero() && !due.IsZero() && due.Before(start) {
		return errors.New("due date cannot be before start date")
	}
	return nil
}

func (s *Service) CreateMilestone(in CreateMilestoneInput) (*domain.Milestone, error) {
	repo, err := s.milestoneRepository()
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, errors.New("milestone title is required")
	}
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		slug = Slug(title)
	}
	if slug == "" {
		return nil, errors.New("milestone slug is required")
	}
	if err := ValidateIdentifier("milestone slug", slug); err != nil {
		return nil, err
	}
	state, err := normalizeMilestoneState(in.State)
	if err != nil {
		return nil, err
	}
	startDate := strings.TrimSpace(in.StartDate)
	dueDate := strings.TrimSpace(in.DueDate)
	if err := validateMilestoneDates(startDate, dueDate); err != nil {
		return nil, err
	}

	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = NewMilestoneID()
	}
	if err := ValidateIdentifier("milestone id", id); err != nil {
		return nil, err
	}
	items, err := repo.List()
	if err != nil {
		return nil, err
	}
	for _, existing := range items {
		if existing.ID == id {
			return nil, fmt.Errorf("milestone id %q already exists", id)
		}
		if existing.Slug == slug {
			return nil, fmt.Errorf("milestone slug %q already exists", slug)
		}
	}

	now := time.Now().UTC()
	m := &domain.Milestone{
		ID:          id,
		Slug:        slug,
		Title:       title,
		State:       state,
		StartDate:   startDate,
		DueDate:     dueDate,
		Description: in.Description,
		CreatedAt:   now,
		UpdatedAt:   now,
		Remotes:     map[string]domain.RemoteRef{},
	}
	if err := repo.Save(m); err != nil {
		return nil, err
	}
	return m, nil
}

func (s *Service) UpdateMilestone(ref string, in UpdateMilestoneInput) (*domain.Milestone, error) {
	repo, err := s.milestoneRepository()
	if err != nil {
		return nil, err
	}
	m, err := repo.Find(ref)
	if err != nil {
		return nil, err
	}
	oldSlug, oldTitle, oldPath := m.Slug, m.Title, m.Path

	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return nil, errors.New("milestone title cannot be empty")
		}
		m.Title = title
	}
	if in.Slug != nil {
		slug := strings.TrimSpace(*in.Slug)
		if slug == "" {
			return nil, errors.New("milestone slug cannot be empty")
		}
		if err := ValidateIdentifier("milestone slug", slug); err != nil {
			return nil, err
		}
		m.Slug = slug
	}
	if in.State != nil {
		state, err := normalizeMilestoneState(*in.State)
		if err != nil {
			return nil, err
		}
		m.State = state
	}
	if in.StartDate != nil {
		m.StartDate = strings.TrimSpace(*in.StartDate)
	}
	if in.DueDate != nil {
		m.DueDate = strings.TrimSpace(*in.DueDate)
	}
	if err := validateMilestoneDates(m.StartDate, m.DueDate); err != nil {
		return nil, err
	}
	if in.Description != nil {
		m.Description = *in.Description
	}

	if m.Slug != oldSlug {
		items, err := repo.List()
		if err != nil {
			return nil, err
		}
		for _, existing := range items {
			if existing.ID != m.ID && existing.Slug == m.Slug {
				return nil, fmt.Errorf("milestone slug %q already exists", m.Slug)
			}
		}
	}

	m.UpdatedAt = time.Now().UTC()
	if m.Slug != oldSlug {
		if err := repo.Rename(m, oldPath); err != nil {
			return nil, err
		}
	} else if err := repo.Save(m); err != nil {
		return nil, err
	}

	if m.Slug != oldSlug || m.Title != oldTitle {
		if _, err := s.normalizeMilestoneReferences(m.ID, oldSlug, oldTitle); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (s *Service) normalizeMilestoneReferences(stableID, oldSlug, oldTitle string) (int, error) {
	updated := 0
	for _, kind := range []domain.Kind{domain.KindEpic, domain.KindIssue} {
		items, err := s.repo.List(kind)
		if err != nil {
			return updated, err
		}
		for _, item := range items {
			ref := strings.TrimSpace(item.Milestone)
			if ref == "" {
				continue
			}
			if ref == oldSlug || strings.EqualFold(ref, oldTitle) {
				item.Milestone = stableID
				item.UpdatedAt = time.Now().UTC()
				if err := s.repo.Save(item); err != nil {
					return updated, err
				}
				updated++
			}
		}
	}
	return updated, nil
}

// DeleteMilestone moves a milestone that no work item uses to the trash and
// forgets its synchronization state. It refuses a milestone still in use;
// DeleteMilestoneAndDetach clears those references first.
func (s *Service) DeleteMilestone(ref string) (*domain.Milestone, error) {
	impact, err := s.MilestoneDeletionImpact(ref)
	if err != nil {
		return nil, err
	}
	if n := len(impact.Items); n > 0 {
		return nil, fmt.Errorf("milestone %q is in use by %d work item(s); detach those work items first", impact.Milestone.ID, n)
	}
	result, err := s.deleteMilestone(impact)
	if err != nil {
		return nil, err
	}
	return result.Milestone, nil
}

func mergeStrings(defaults, explicit []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, values := range [][]string{defaults, explicit} {
		for _, value := range values {
			if value != "" && !seen[value] {
				seen[value] = true
				out = append(out, value)
			}
		}
	}
	return out
}

type RenameResult struct {
	Item              *domain.WorkItem
	PreviousTitle     string
	PreviousSlug      string
	UpdatedReferences int
}

// RenameWorkItem changes a work item's display title and slug while preserving
// its stable local ID. References that still use the old slug are normalized to
// the stable ID so the rename cannot break the hierarchy or dependencies.
func (s *Service) RenameWorkItem(kind domain.Kind, ref, title string) (*RenameResult, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, errors.New("new title is required")
	}
	item, err := s.repo.Find(kind, ref)
	if err != nil {
		return nil, err
	}
	newSlug := Slug(title)
	if newSlug == "" {
		return nil, errors.New("new title does not produce a valid slug")
	}
	if existing, findErr := s.repo.Find(kind, newSlug); findErr == nil && existing.ID != item.ID {
		return nil, fmt.Errorf("%s slug %q already exists", kind, newSlug)
	}

	oldTitle, oldSlug, oldPath := item.Title, item.Slug, item.Path
	item.Title = title
	item.Slug = newSlug
	item.UpdatedAt = time.Now().UTC()
	if err := s.repo.Rename(item, oldPath); err != nil {
		return nil, err
	}

	updated, err := s.normalizeReferences(item.ID, oldSlug)
	if err != nil {
		return nil, err
	}
	return &RenameResult{Item: item, PreviousTitle: oldTitle, PreviousSlug: oldSlug, UpdatedReferences: updated}, nil
}

func (s *Service) normalizeReferences(stableID, oldSlug string) (int, error) {
	if oldSlug == "" || oldSlug == stableID {
		return 0, nil
	}
	updated := 0
	for _, kind := range []domain.Kind{domain.KindEpic, domain.KindIssue} {
		items, err := s.repo.List(kind)
		if err != nil {
			return updated, err
		}
		for _, candidate := range items {
			changed := false
			if candidate.Parent == oldSlug {
				candidate.Parent = stableID
				changed = true
			}
			for i, dep := range candidate.DependsOn {
				if dep == oldSlug {
					candidate.DependsOn[i] = stableID
					changed = true
				}
			}
			if changed {
				candidate.UpdatedAt = time.Now().UTC()
				if err := s.repo.Save(candidate); err != nil {
					return updated, err
				}
				updated++
			}
		}
	}
	return updated, nil
}

func (s *Service) RenameProject(ref, name string) (*domain.Project, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, "", errors.New("new project name is required")
	}
	project, err := s.projects.Find(ref)
	if err != nil {
		return nil, "", err
	}
	projects, err := s.projects.List()
	if err != nil {
		return nil, "", err
	}
	for _, candidate := range projects {
		if candidate.ID != project.ID && strings.EqualFold(candidate.Name, name) {
			return nil, "", fmt.Errorf("project name %q already exists", name)
		}
	}
	oldName := project.Name
	project.Name = name
	project.UpdatedAt = time.Now().UTC()
	if err := s.projects.Save(project); err != nil {
		return nil, "", err
	}
	return project, oldName, nil
}

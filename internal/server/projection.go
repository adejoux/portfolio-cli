package server

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/service"
)

type PortfolioResponse struct {
	Revision   uint64          `json:"revision"`
	LoadedAt   time.Time       `json:"loadedAt"`
	Remote     string          `json:"remote,omitempty"`
	Counts     PortfolioCounts `json:"counts"`
	Epics      []WorkItemDTO   `json:"epics"`
	Issues     []WorkItemDTO   `json:"issues"`
	Projects   []ProjectDTO    `json:"projects"`
	Milestones []MilestoneDTO  `json:"milestones"`
}

type PortfolioCounts struct {
	Epics      int `json:"epics"`
	Issues     int `json:"issues"`
	Projects   int `json:"projects"`
	Milestones int `json:"milestones"`
}

type AssigneeDTO struct {
	Username string `json:"username"`
	Name     string `json:"name,omitempty"`
}

type WorkItemDTO struct {
	ID            string            `json:"id"`
	Slug          string            `json:"slug"`
	Kind          domain.Kind       `json:"kind"`
	Title         string            `json:"title"`
	Description   string            `json:"description,omitempty"`
	Content       string            `json:"content,omitempty"`
	ContentSource string            `json:"contentSource,omitempty"`
	ContentError  string            `json:"contentError,omitempty"`
	Project       string            `json:"project,omitempty"`
	State         string            `json:"state"`
	Status        string            `json:"status,omitempty"`
	Weight        *int              `json:"weight,omitempty"`
	Parent        string            `json:"parent,omitempty"`
	Milestone     string            `json:"milestone,omitempty"`
	Labels        []string          `json:"labels,omitempty"`
	Assignees     []AssigneeDTO     `json:"assignees,omitempty"`
	DependsOn     []string          `json:"dependsOn,omitempty"`
	Remote        *RemoteRefDTO     `json:"remote,omitempty"`
	CreatedAt     time.Time         `json:"createdAt"`
	UpdatedAt     time.Time         `json:"updatedAt"`
	Path          string            `json:"path,omitempty"`
	Extra         map[string]string `json:"extra,omitempty"`
}

type RemoteRefDTO struct {
	ID        string `json:"id,omitempty"`
	IID       string `json:"iid,omitempty"`
	Reference string `json:"reference,omitempty"`
	URL       string `json:"url,omitempty"`
}

type ProjectDTO struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Description   string    `json:"description,omitempty"`
	Remote        string    `json:"remote,omitempty"`
	GitLabPath    string    `json:"gitlabPath,omitempty"`
	GitLabURL     string    `json:"gitlabUrl,omitempty"`
	IssueTemplate string    `json:"issueTemplate,omitempty"`
	Owners        []string  `json:"owners,omitempty"`
	Labels        []string  `json:"defaultLabels,omitempty"`
	Assignees     []string  `json:"defaultAssignees,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	Path          string    `json:"path,omitempty"`
	Workspace     string    `json:"workspace,omitempty"`
	AgentsFile    string    `json:"agentsFile,omitempty"`
	AuthoringRef  string    `json:"authoringRef,omitempty"`
}

type MilestoneDTO struct {
	ID          string        `json:"id"`
	Slug        string        `json:"slug"`
	Title       string        `json:"title"`
	State       string        `json:"state"`
	StartDate   string        `json:"startDate,omitempty"`
	DueDate     string        `json:"dueDate,omitempty"`
	Description string        `json:"description,omitempty"`
	Remote      *RemoteRefDTO `json:"remote,omitempty"`
	CreatedAt   time.Time     `json:"createdAt"`
	UpdatedAt   time.Time     `json:"updatedAt"`
	Path        string        `json:"path,omitempty"`
}

type MilestoneSummaryDTO struct {
	MilestoneDTO
	TotalItems  int `json:"totalItems"`
	OpenItems   int `json:"openItems"`
	ClosedItems int `json:"closedItems"`
	Epics       int `json:"epics"`
	Issues      int `json:"issues"`
	Progress    int `json:"progress"`
}

type MilestoneViewDTO struct {
	MilestoneSummaryDTO
	Items []WorkItemDTO `json:"items"`
}

type MilestonesViewResponse struct {
	Revision   uint64                `json:"revision"`
	Milestones []MilestoneSummaryDTO `json:"milestones"`
}

type SearchResultDTO struct {
	ID          string      `json:"id"`
	Slug        string      `json:"slug"`
	Kind        domain.Kind `json:"kind"`
	Title       string      `json:"title"`
	Project     string      `json:"project,omitempty"`
	State       string      `json:"state"`
	Parent      string      `json:"parent,omitempty"`
	Path        string      `json:"path,omitempty"`
	Description string      `json:"description,omitempty"`
	Rank        float64     `json:"rank"`
}

type GraphResponse struct {
	Revision uint64      `json:"revision"`
	Nodes    []GraphNode `json:"nodes"`
	Edges    []GraphEdge `json:"edges"`
}

type GraphNode struct {
	ID            string        `json:"id"`
	Kind          domain.Kind   `json:"kind"`
	Title         string        `json:"title"`
	State         string        `json:"state"`
	Status        string        `json:"status,omitempty"`
	Weight        *int          `json:"weight,omitempty"`
	Project       string        `json:"project,omitempty"`
	ProjectName   string        `json:"projectName,omitempty"`
	Milestone     string        `json:"milestone,omitempty"`
	Labels        []string      `json:"labels,omitempty"`
	Assignees     []AssigneeDTO `json:"assignees,omitempty"`
	Description   string        `json:"description,omitempty"`
	Content       string        `json:"content,omitempty"`
	ContentSource string        `json:"contentSource,omitempty"`
	URL           string        `json:"url,omitempty"`
	RemoteRef     string        `json:"remoteRef,omitempty"`
}

type GraphEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
}

func projectPortfolio(cfg config.Config, snap service.Snapshot) PortfolioResponse {
	out := PortfolioResponse{
		Revision: snap.Revision,
		LoadedAt: snap.LoadedAt,
		Remote:   snap.Remote,
		Counts: PortfolioCounts{
			Epics: len(snap.Epics), Issues: len(snap.Issues),
			Projects: len(snap.Projects), Milestones: len(snap.Milestones),
		},
	}
	out.Epics = make([]WorkItemDTO, 0, len(snap.Epics))
	for _, item := range snap.Epics {
		out.Epics = append(out.Epics, workItemDTO(cfg, snap, item))
	}
	out.Issues = make([]WorkItemDTO, 0, len(snap.Issues))
	for _, item := range snap.Issues {
		out.Issues = append(out.Issues, workItemDTO(cfg, snap, item))
	}
	out.Projects = make([]ProjectDTO, 0, len(snap.Projects))
	for _, project := range snap.Projects {
		out.Projects = append(out.Projects, projectDTO(cfg, snap.Remote, project))
	}
	out.Milestones = make([]MilestoneDTO, 0, len(snap.Milestones))
	for _, milestone := range snap.Milestones {
		out.Milestones = append(out.Milestones, milestoneDTO(cfg, snap.Remote, milestone))
	}
	return out
}

func assigneeDTOs(snap service.Snapshot, usernames []string) []AssigneeDTO {
	if len(usernames) == 0 {
		return nil
	}
	out := make([]AssigneeDTO, 0, len(usernames))
	for _, username := range usernames {
		username = strings.TrimSpace(username)
		if username == "" {
			continue
		}
		dto := AssigneeDTO{Username: username}
		if user, ok := snap.Users[strings.ToLower(username)]; ok {
			dto.Name = strings.TrimSpace(user.Name)
		}
		out = append(out, dto)
	}
	return out
}

func workItemDTO(cfg config.Config, snap service.Snapshot, item *domain.WorkItem) WorkItemDTO {
	dto := WorkItemDTO{
		ID: item.ID, Slug: item.Slug, Kind: item.Kind, Title: item.Title,
		Description: item.Description, Content: item.Description, ContentSource: "read-model",
		Project: item.Project, State: item.State,
		Status: item.Status, Weight: item.Weight, Parent: item.Parent, Milestone: item.Milestone,
		Labels:    append([]string(nil), item.Labels...),
		Assignees: assigneeDTOs(snap, item.Assignees),
		DependsOn: append([]string(nil), item.DependsOn...),
		CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt, Path: item.Path,
	}
	if ref, ok := item.Remotes[snap.Remote]; ok {
		dto.Remote = &RemoteRefDTO{
			ID: ref.ID, IID: ref.IID, Reference: ref.Reference,
			URL: gitLabWorkItemURL(cfg, snap, item, ref),
		}
	}
	return dto
}

func projectDTO(cfg config.Config, activeRemote string, project *domain.Project) ProjectDTO {
	return ProjectDTO{
		ID: project.ID, Name: project.Name, Description: project.Description,
		Remote: project.GitLab.Remote, GitLabPath: project.GitLab.Path,
		GitLabURL:     gitLabProjectURL(cfg, activeRemote, project),
		IssueTemplate: project.Defaults.IssueTemplate,
		Owners:        append([]string(nil), project.Owners...),
		Labels:        append([]string(nil), project.Defaults.Labels...),
		Assignees:     append([]string(nil), project.Defaults.Assignees...),
		CreatedAt:     project.CreatedAt, UpdatedAt: project.UpdatedAt,
		Path:      project.Path,
		Workspace: project.Authoring.Workspace, AgentsFile: project.Authoring.AgentsFile, AuthoringRef: project.Authoring.Ref,
	}
}

func milestoneDTO(cfg config.Config, activeRemote string, m *domain.Milestone) MilestoneDTO {
	dto := MilestoneDTO{
		ID: m.ID, Slug: m.Slug, Title: m.Title, State: m.State,
		StartDate: m.StartDate, DueDate: m.DueDate,
		Description: m.Description,
		CreatedAt:   m.CreatedAt, UpdatedAt: m.UpdatedAt,
		Path: m.Path,
	}
	if ref, ok := m.Remotes[activeRemote]; ok {
		url := strings.TrimSpace(ref.URL)
		dto.Remote = &RemoteRefDTO{
			ID: ref.ID, IID: ref.IID, Reference: ref.Reference, URL: url,
		}
	}
	return dto
}

func milestoneItems(snap service.Snapshot, milestone *domain.Milestone) []*domain.WorkItem {
	if milestone == nil {
		return nil
	}
	all := make([]*domain.WorkItem, 0, len(snap.Epics)+len(snap.Issues))
	all = append(all, snap.Epics...)
	all = append(all, snap.Issues...)

	out := make([]*domain.WorkItem, 0)
	for _, item := range all {
		ref := strings.TrimSpace(item.Milestone)
		if ref == "" {
			continue
		}
		if ref == milestone.ID || ref == milestone.Slug || strings.EqualFold(ref, milestone.Title) {
			out = append(out, item)
			continue
		}
		if snap.Index != nil {
			if resolved := snap.Index.Milestone(ref); resolved != nil && resolved.ID == milestone.ID {
				out = append(out, item)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind == domain.KindEpic
		}
		return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
	})
	return out
}

func milestoneSummaryDTO(cfg config.Config, snap service.Snapshot, milestone *domain.Milestone) MilestoneSummaryDTO {
	items := milestoneItems(snap, milestone)
	summary := MilestoneSummaryDTO{
		MilestoneDTO: milestoneDTO(cfg, snap.Remote, milestone),
		TotalItems:   len(items),
	}
	for _, item := range items {
		if item.Kind == domain.KindEpic {
			summary.Epics++
		} else if item.Kind == domain.KindIssue {
			summary.Issues++
		}
		if strings.EqualFold(strings.TrimSpace(item.State), "closed") {
			summary.ClosedItems++
		} else {
			summary.OpenItems++
		}
	}
	if summary.TotalItems > 0 {
		summary.Progress = summary.ClosedItems * 100 / summary.TotalItems
	}
	return summary
}

func milestoneViewDTO(cfg config.Config, snap service.Snapshot, milestone *domain.Milestone) MilestoneViewDTO {
	view := MilestoneViewDTO{
		MilestoneSummaryDTO: milestoneSummaryDTO(cfg, snap, milestone),
	}
	for _, item := range milestoneItems(snap, milestone) {
		view.Items = append(view.Items, workItemDTO(cfg, snap, item))
	}
	return view
}

func projectMilestonesView(cfg config.Config, snap service.Snapshot) MilestonesViewResponse {
	out := MilestonesViewResponse{
		Revision:   snap.Revision,
		Milestones: make([]MilestoneSummaryDTO, 0, len(snap.Milestones)),
	}
	for _, milestone := range snap.Milestones {
		out.Milestones = append(out.Milestones, milestoneSummaryDTO(cfg, snap, milestone))
	}
	sort.SliceStable(out.Milestones, func(i, j int) bool {
		a, b := out.Milestones[i], out.Milestones[j]
		if a.State != b.State {
			return strings.ToLower(a.State) == "open"
		}
		if a.DueDate != b.DueDate {
			if a.DueDate == "" {
				return false
			}
			if b.DueDate == "" {
				return true
			}
			return a.DueDate < b.DueDate
		}
		return strings.ToLower(a.Title) < strings.ToLower(b.Title)
	})
	return out
}

func projectGraph(cfg config.Config, snap service.Snapshot) GraphResponse {
	nodes := make([]GraphNode, 0, len(snap.Epics)+len(snap.Issues))
	edges := make([]GraphEdge, 0, len(snap.Epics)+len(snap.Issues))

	projectNames := make(map[string]string, len(snap.Projects))
	for _, p := range snap.Projects {
		projectNames[p.ID] = p.Name
	}

	all := make([]*domain.WorkItem, 0, len(snap.Epics)+len(snap.Issues))
	all = append(all, snap.Epics...)
	all = append(all, snap.Issues...)
	for _, item := range all {
		ref := item.Remotes[snap.Remote]
		nodes = append(nodes, GraphNode{
			ID: item.ID, Kind: item.Kind, Title: item.Title, State: item.State,
			Status: item.Status, Weight: item.Weight, Project: item.Project, ProjectName: projectNames[item.Project],
			Milestone:   item.Milestone,
			Labels:      append([]string(nil), item.Labels...),
			Assignees:   assigneeDTOs(snap, item.Assignees),
			Description: item.Description,
			Content:     item.Description, ContentSource: "read-model",
			URL:       gitLabWorkItemURL(cfg, snap, item, ref),
			RemoteRef: ref.Reference,
		})
		if strings.TrimSpace(item.Parent) != "" && snap.Index != nil {
			if parent := snap.Index.Item(item.Parent); parent != nil {
				edges = append(edges, GraphEdge{
					ID:     fmt.Sprintf("hierarchy:%s:%s", parent.ID, item.ID),
					Source: parent.ID, Target: item.ID, Kind: "hierarchy",
				})
			}
		}
		for _, dependencyRef := range item.DependsOn {
			if snap.Index == nil {
				continue
			}
			if dependency := snap.Index.Item(dependencyRef); dependency != nil {
				edges = append(edges, GraphEdge{
					ID:     fmt.Sprintf("dependency:%s:%s", dependency.ID, item.ID),
					Source: dependency.ID, Target: item.ID, Kind: "dependency",
				})
			}
		}
	}

	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].Kind != nodes[j].Kind {
			return nodes[i].Kind == domain.KindEpic
		}
		return strings.ToLower(nodes[i].Title) < strings.ToLower(nodes[j].Title)
	})
	sort.SliceStable(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return GraphResponse{Revision: snap.Revision, Nodes: nodes, Edges: edges}
}

func gitLabBaseURL(cfg config.Config, remoteName string) string {
	rcfg, ok := cfg.Remotes[remoteName]
	if !ok {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(rcfg.URL), "/")
}

func gitLabProjectURL(cfg config.Config, activeRemote string, project *domain.Project) string {
	if project == nil || strings.TrimSpace(project.GitLab.Path) == "" {
		return ""
	}
	remoteName := strings.TrimSpace(project.GitLab.Remote)
	if remoteName == "" {
		remoteName = activeRemote
	}
	base := gitLabBaseURL(cfg, remoteName)
	if base == "" {
		return ""
	}
	return base + "/" + strings.TrimLeft(strings.TrimSpace(project.GitLab.Path), "/")
}

func gitLabWorkItemURL(cfg config.Config, snap service.Snapshot, item *domain.WorkItem, ref domain.RemoteRef) string {
	if u := strings.TrimSpace(ref.URL); strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
		return u
	}
	iid := strings.TrimSpace(ref.IID)
	if iid == "" {
		iid = remoteIIDFromReference(ref.Reference)
	}
	if iid == "" {
		return ""
	}
	switch item.Kind {
	case domain.KindIssue:
		if snap.Index == nil {
			return ""
		}
		return joinIssueURL(gitLabProjectURL(cfg, snap.Remote, snap.Index.Project(item.Project)), iid)
	case domain.KindEpic:
		base := gitLabBaseURL(cfg, snap.Remote)
		rcfg, ok := cfg.Remotes[snap.Remote]
		if !ok || base == "" || strings.TrimSpace(rcfg.GroupPath) == "" {
			return ""
		}
		return base + "/groups/" + strings.Trim(strings.TrimSpace(rcfg.GroupPath), "/") + "/-/epics/" + iid
	default:
		return ""
	}
}

func joinIssueURL(projectURL, iid string) string {
	if projectURL == "" || iid == "" {
		return ""
	}
	return strings.TrimRight(projectURL, "/") + "/-/issues/" + iid
}

func remoteIIDFromReference(ref string) string {
	ref = strings.TrimSpace(ref)
	ref = strings.TrimLeft(ref, "#&!")
	for i, r := range ref {
		if r < '0' || r > '9' {
			return ref[:i]
		}
	}
	return ref
}

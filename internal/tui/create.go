package tui

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/adejoux/portfolio-cli/internal/domain"
	portfolioimport "github.com/adejoux/portfolio-cli/internal/importer"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/adejoux/portfolio-cli/internal/service"
	"github.com/adejoux/tuikit/editor"
)

type createForm struct {
	Title         string
	Kind          domain.Kind
	Project       bool
	Import        bool
	Editing       bool
	OriginalID    string
	OriginalTitle string
	OriginalPath  string
	Fields        []createField
	Cursor        int
	Context       string
	Submitting    bool
	Picker        *pickerState
	Description   string
	Assistant     *llmAssistantState
}

type createResultMsg struct {
	ID       string
	Kind     domain.Kind
	Title    string
	Path     string
	Imported bool
	Err      error
}

type createdItem struct {
	ID    string
	Kind  domain.Kind
	Title string
	Path  string
}

func (m Model) newContextualImportForm() (*createForm, error) {
	if strings.TrimSpace(m.remote) == "" {
		return nil, fmt.Errorf("no GitLab remote configured")
	}
	switch m.page {
	case PageIssues:
		projects := projectOptions(m.projects, m.remote, true)
		if len(projects) == 0 {
			return nil, fmt.Errorf("no local project mapped to remote %q; import a project first", m.remote)
		}
		return &createForm{
			Title: "Import issue", Kind: domain.KindIssue, Import: true,
			Fields: []createField{
				{Key: "iid", Label: "GitLab IID", Kind: createText, Required: true, Hint: "for example 123 for #123"},
				pickerField("project", "Project", projects, projects[0].Value, true),
				selectField("update", "Existing item", yesNoOptions("Skip", "Update"), "false", true),
			},
			Context: "Imports the GitLab issue into the selected local project.",
		}, nil
	case PageEpics:
		return &createForm{
			Title: "Import epic", Kind: domain.KindEpic, Import: true,
			Fields: []createField{
				{Key: "iid", Label: "GitLab IID", Kind: createText, Required: true, Hint: "epic/work-item IID"},
				selectField("children", "Children", yesNoOptions("No", "Recursive"), "true", true),
				selectField("update", "Existing item", yesNoOptions("Skip", "Update"), "false", true),
			},
			Context: "Imports a group-level epic. Recursive mode also imports mapped descendants.",
		}, nil
	case PageMilestones:
		return &createForm{
			Title: "Import milestone", Kind: domain.KindMilestone, Import: true,
			Fields: []createField{
				{Key: "iid", Label: "GitLab IID", Kind: createText, Required: true, Hint: "group milestone IID"},
				selectField("update", "Existing item", yesNoOptions("Skip", "Update"), "false", true),
			},
			Context: "Imports a global milestone from the configured GitLab group.",
		}, nil
	case PageProjects:
		return &createForm{
			Title: "Import project", Project: true, Import: true,
			Fields: []createField{
				pathCompletionField("path", "GitLab path", "group/subgroup/project", m.projectPathCandidates()),
				{Key: "id", Label: "Local ID", Kind: createText, Hint: "optional; defaults to project-name slug"},
				selectField("update", "Existing project", yesNoOptions("Fail", "Update"), "false", true),
			},
			Context: "Imports GitLab project metadata and stores its path/remote mapping locally.",
		}, nil
	default:
		return nil, fmt.Errorf("import is available from Issues, Epics, Milestones and Projects views")
	}
}

func (m Model) newContextualCreateForm() (*createForm, error) {
	switch m.page {
	case PageMilestones:
		return m.newMilestoneForm(), nil
	case PageProjects:
		return m.newProjectForm(), nil
	case PageSync:
		return nil, fmt.Errorf("creation is not available from the Sync view")
	case PageBoard:
		milestone := ""
		if len(m.filters[FilterMilestone]) == 1 && m.filters[FilterMilestone][0] != emptyFilterValue {
			milestone = m.filters[FilterMilestone][0]
		}
		parent := ""
		if len(m.filters[FilterEpic]) == 1 && m.filters[FilterEpic][0] != emptyFilterValue {
			parent = m.filters[FilterEpic][0]
		}
		project := ""
		if len(m.filters[FilterProject]) == 1 && m.filters[FilterProject][0] != emptyFilterValue {
			project = m.filters[FilterProject][0]
		}
		var f *createForm
		if m.boardKindValue() == domain.KindEpic {
			f = m.newEpicForm(parent, milestone)
		} else {
			f = m.newIssueForm(project, parent, milestone)
		}
		cols := m.boardColumns()
		if m.boardColumn >= 0 && m.boardColumn < len(cols) {
			setFormValue(f, "status", cols[m.boardColumn].Name)
		}
		return f, nil
	case PageEpics:
		r, ok := m.selected()
		if ok && r.Kind == domain.KindEpic {
			return m.newEpicForm(r.ID, milestoneIDForRef(m.milestones, r.Milestone)), nil
		}
		return m.newEpicForm("", ""), nil
	case PageIssues:
		r, ok := m.selected()
		if ok && r.Kind == domain.KindIssue {
			return m.newIssueForm(r.Project, epicIDForRef(m.epics, r.Parent), milestoneIDForRef(m.milestones, r.Milestone)), nil
		}
		parent := ""
		if epic := m.currentEpicFilter(); epic != "" {
			parent = epic
		}
		return m.newIssueForm("", parent, ""), nil
	case PagePortfolio:
		r, ok := m.selected()
		if !ok || r.Synthetic {
			return m.newEpicForm("", ""), nil
		}
		switch r.Kind {
		case domain.KindEpic:
			return m.newEpicForm(r.ID, milestoneIDForRef(m.milestones, r.Milestone)), nil
		case domain.KindIssue:
			return m.newIssueForm(r.Project, epicIDForRef(m.epics, r.Parent), milestoneIDForRef(m.milestones, r.Milestone)), nil
		default:
			return m.newEpicForm("", ""), nil
		}
	default:
		return nil, fmt.Errorf("creation is not available here")
	}
}

// newIssueFromSelectionForm creates an issue for the selected milestone or
// project (N on those pages). On a work item listed below one, the item's
// own milestone or project is used, so the new issue lands next to it.
func (m Model) newIssueFromSelectionForm() (*createForm, error) {
	r, ok := m.selected()
	if !ok {
		return nil, fmt.Errorf("select a milestone or project first")
	}
	switch m.page {
	case PageMilestones:
		milestone := r.ID
		if r.Kind != domain.KindMilestone {
			milestone = milestoneIDForRef(m.milestones, r.Milestone)
		}
		if milestone == "" {
			return nil, fmt.Errorf("select a milestone first")
		}
		return m.newIssueForm("", "", milestone), nil
	case PageProjects:
		if r.Project == "" {
			return nil, fmt.Errorf("select a project first")
		}
		return m.newIssueForm(r.Project, "", ""), nil
	}
	return nil, fmt.Errorf("new issue (N) is available from the Milestones and Projects pages")
}

func (m Model) newIssueForm(projectID, parentID, milestoneID string) *createForm {
	projects := projectOptions(m.projects, m.remote, false)
	parents := append([]createOption{{Label: "— none —", Value: ""}}, epicOptions(m.epics)...)
	milestones := append([]createOption{{Label: "— none —", Value: ""}}, milestoneOptions(m.milestones)...)
	templates := append([]createOption{{Label: "— project default —", Value: ""}}, templateOptions(m.cfg.Storage.Root, m.cfg.Templates.IssuesDir)...)

	fields := []createField{
		{Key: "title", Label: "Title", Kind: createText, Required: true, Hint: "Issue title"},
		{Key: "weight", Label: "Weight", Kind: createText, Hint: "optional non-negative integer"},
		pickerField("project", "Project", projects, projectID, true),
		pickerField("parent", "Parent epic", parents, parentID, false),
		pickerField("milestone", "Milestone", milestones, milestoneID, false),
		selectField("status", "Status", m.issueStatusOptions(), "To do", false),
		selectField("template", "Template", templates, "", false),
		completionField("labels", "Labels", "comma-separated", m.localLabelCandidates()),
		completionOptionsField("assignees", "Assignees", "name or username; stores username", m.localAssigneeCandidates(), false),
	}
	return &createForm{Title: "New issue", Kind: domain.KindIssue, Fields: fields, Context: "Select existing project / epic / milestone. Description is edited after creation."}
}

func (m Model) newEpicForm(parentID, milestoneID string) *createForm {
	parents := append([]createOption{{Label: "— root epic —", Value: ""}}, epicOptions(m.epics)...)
	milestones := append([]createOption{{Label: "— none —", Value: ""}}, milestoneOptions(m.milestones)...)
	templates := append([]createOption{{Label: "— global default —", Value: ""}}, templateOptions(m.cfg.Storage.Root, m.cfg.Templates.EpicsDir)...)
	fields := []createField{
		{Key: "title", Label: "Title", Kind: createText, Required: true, Hint: "Epic title"},
		{Key: "weight", Label: "Weight", Kind: createText, Hint: "optional non-negative integer"},
		pickerField("parent", "Parent epic", parents, parentID, false),
		pickerField("milestone", "Milestone", milestones, milestoneID, false),
		selectField("template", "Template", templates, "", false),
		completionField("labels", "Labels", "comma-separated", m.localLabelCandidates()),
		completionOptionsField("assignees", "Assignees", "name or username; stores username", m.localAssigneeCandidates(), false),
	}
	return &createForm{Title: "New epic", Kind: domain.KindEpic, Fields: fields, Context: "Epics are global. Description is edited after creation."}
}

func (m Model) newMilestoneForm() *createForm {
	return &createForm{
		Title: "New milestone",
		Kind:  domain.KindMilestone,
		Fields: []createField{
			{Key: "title", Label: "Title", Kind: createText, Required: true, Hint: "Milestone title"},
			{Key: "start_date", Label: "Start date", Kind: createText, Hint: "YYYY-MM-DD (optional)"},
			{Key: "due_date", Label: "Due date", Kind: createText, Hint: "YYYY-MM-DD (optional)"},
		},
		Context: "Global milestone at the GitLab group level. Description is edited after creation.",
	}
}

func (m Model) newProjectForm() *createForm {
	remotes := []createOption{{Label: "— none —", Value: ""}}
	names := make([]string, 0, len(m.cfg.Remotes))
	for name := range m.cfg.Remotes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		remotes = append(remotes, createOption{Label: name, Value: name})
	}
	templates := append([]createOption{{Label: "— global/default —", Value: ""}}, templateOptions(m.cfg.Storage.Root, m.cfg.Templates.IssuesDir)...)
	return &createForm{
		Title:   "New project",
		Project: true,
		Fields: []createField{
			{Key: "name", Label: "Name", Kind: createText, Required: true, Hint: "Project display name"},
			{Key: "id", Label: "ID", Kind: createText, Hint: "optional; generated from name"},
			selectField("remote", "GitLab remote", remotes, m.remote, false),
			pathCompletionField("gitlab_path", "GitLab path", "group/subgroup/project", m.projectPathCandidates()),
			selectField("issue_template", "Issue template", templates, "", false),
			{Key: "workspace", Label: "Workspace", Kind: createText, Hint: "optional local checkout path"},
			{Key: "agents_file", Label: "AGENTS file", Kind: createText, Hint: "defaults to AGENTS.md"},
			{Key: "authoring_ref", Label: "Authoring ref", Kind: createText, Hint: "defaults to GitLab default branch"},
			completionField("labels", "Default labels", "comma-separated", m.localLabelCandidates()),
			completionOptionsField("assignees", "Default assignees", "name or username; stores username", m.localAssigneeCandidates(), false),
			completionOptionsField("owners", "Owners", "name or username; stores username", m.localAssigneeCandidates(), false),
		},
		Context: "Create the project here; issue forms only select existing projects.",
	}
}

func (f *createForm) fieldValue(key string) string {
	for _, field := range f.Fields {
		if field.Key != key {
			continue
		}
		if field.Kind == createSelect || field.Kind == createPicker {
			if len(field.Options) == 0 || field.Selected < 0 || field.Selected >= len(field.Options) {
				return ""
			}
			return field.Options[field.Selected].Value
		}
		return strings.TrimSpace(field.Input.Value())
	}
	return ""
}

func (f *createForm) validate() error {
	for _, field := range f.Fields {
		if field.Required && strings.TrimSpace(f.valueFor(field)) == "" {
			return fmt.Errorf("%s is required", field.Label)
		}
	}
	if _, err := parseWeight(f.fieldValue("weight")); err != nil {
		return err
	}
	if f.Kind == domain.KindMilestone {
		for _, key := range []string{"start_date", "due_date"} {
			value := f.fieldValue(key)
			if value != "" {
				if _, err := time.Parse("2006-01-02", value); err != nil {
					return fmt.Errorf("%s must use YYYY-MM-DD", strings.ReplaceAll(key, "_", " "))
				}
			}
		}
	}
	return nil
}

func (f *createForm) valueFor(field createField) string {
	if field.Kind == createSelect || field.Kind == createPicker {
		if len(field.Options) == 0 || field.Selected < 0 || field.Selected >= len(field.Options) {
			return ""
		}
		return field.Options[field.Selected].Value
	}
	return field.Input.Value()
}

func (m Model) handleCreateKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.createForm == nil {
		return m, nil
	}
	f := m.createForm
	if f.Assistant != nil {
		return m.handleLLMAssistantKey(msg)
	}

	if f.Picker != nil {
		return m.handlePickerKey(msg)
	}
	if msg.String() == "ctrl+y" && f.Editing && f.Kind == domain.KindEpic {
		return m.startEpicSynthesis()
	}

	key := msg.String()
	field := &f.Fields[f.Cursor]

	switch key {
	case "esc":
		m.createForm = nil
		m.status = "Form cancelled"
		return m, nil
	case "tab":
		if field.Kind == createCompletion && acceptCompletion(field) {
			return m, nil
		}
		return m, moveCreateCursor(f, 1)
	case "shift+tab":
		return m, moveCreateCursor(f, -1)
	case "up":
		if field.Kind == createCompletion && len(field.Suggestions) > 0 {
			field.SuggestPos = (field.SuggestPos - 1 + len(field.Suggestions)) % len(field.Suggestions)
			return m, nil
		}
		if field.Kind != createText && field.Kind != createCompletion {
			return m, moveCreateCursor(f, -1)
		}
	case "down":
		if field.Kind == createCompletion && len(field.Suggestions) > 0 {
			field.SuggestPos = (field.SuggestPos + 1) % len(field.Suggestions)
			return m, nil
		}
		if field.Kind != createText && field.Kind != createCompletion {
			return m, moveCreateCursor(f, 1)
		}
	case "left":
		if field.Kind == createSelect && len(field.Options) > 0 {
			field.Selected = (field.Selected - 1 + len(field.Options)) % len(field.Options)
			return m, nil
		}
	case "right":
		if field.Kind == createSelect && len(field.Options) > 0 {
			field.Selected = (field.Selected + 1) % len(field.Options)
			return m, nil
		}
	case "space":
		if field.Kind == createSelect && len(field.Options) > 0 {
			field.Selected = (field.Selected + 1) % len(field.Options)
			return m, nil
		}
	case "enter":
		if field.Kind == createCompletion && acceptCompletion(field) {
			return m, nil
		}
		if field.Kind == createPicker {
			return m, openFieldPicker(f)
		}
		if f.Cursor < len(f.Fields)-1 {
			return m, moveCreateCursor(f, 1)
		}
		return m.submitCreateForm()
	case "ctrl+s":
		return m.submitCreateForm()
	case "ctrl+g":
		if f.Import || f.Project || (f.Kind != domain.KindIssue && f.Kind != domain.KindEpic) {
			return m, nil
		}
		if !m.llmStatus.Available {
			m.err = fmt.Errorf("writing assistant unavailable: %s", m.llmStatus.Reason)
			m.status = "Writing assistant unavailable"
			return m, nil
		}
		for i := range f.Fields {
			if f.Fields[i].Kind == createText || f.Fields[i].Kind == createCompletion {
				f.Fields[i].Input.Blur()
			}
		}
		prompt := textinput.New()
		prompt.Prompt = ""
		prompt.Placeholder = "What should this item achieve?"
		prompt.CharLimit = 0
		prompt.SetWidth(60)
		f.Assistant = &llmAssistantState{Prompt: prompt, UseContext: true, ContextProject: f.fieldValue("project")}
		m.err = nil
		m.status = "Writing assistant"
		return m, tea.Batch(f.Assistant.Prompt.Focus(), m.llmContextCmd(f.Assistant.ContextProject, false))
	}

	if field.Kind == createText || field.Kind == createCompletion {
		var cmd tea.Cmd
		field.Input, cmd = field.Input.Update(msg)
		field.Value = field.Input.Value()
		if field.Kind == createCompletion {
			refreshCompletion(field)
		}
		if f.Project {
			return m, tea.Batch(cmd, m.scheduleProjectSearch())
		}
		return m, cmd
	}
	return m, nil
}

func (m Model) handlePickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.createForm
	if f == nil || f.Picker == nil {
		return m, nil
	}
	ps := f.Picker
	field := &f.Fields[ps.FieldIndex]

	switch msg.String() {
	case "esc":
		f.Picker = nil
		return m, focusCreateField(f)
	case "up", "ctrl+p":
		if len(ps.Filtered) > 0 {
			ps.Cursor = (ps.Cursor - 1 + len(ps.Filtered)) % len(ps.Filtered)
		}
		return m, nil
	case "down", "ctrl+n":
		if len(ps.Filtered) > 0 {
			ps.Cursor = (ps.Cursor + 1) % len(ps.Filtered)
		}
		return m, nil
	case "enter":
		if len(ps.Filtered) > 0 {
			field.Selected = ps.Filtered[ps.Cursor]
		}
		f.Picker = nil
		return m, focusCreateField(f)
	}

	var cmd tea.Cmd
	ps.Query, cmd = ps.Query.Update(msg)
	filterPicker(f)
	return m, cmd
}

func (m Model) submitCreateForm() (tea.Model, tea.Cmd) {
	f := m.createForm
	if f == nil {
		return m, nil
	}
	if err := f.validate(); err != nil {
		m.err = err
		m.status = map[bool]string{true: "Cannot save changes", false: "Cannot create item"}[f.Editing]
		return m, nil
	}
	f.Submitting = true
	m.busy = true
	m.err = nil
	if f.Editing {
		m.status = "Saving changes…"
		return m, m.editCmd(*f)
	}
	if f.Import {
		m.status = f.Title + "…"
		return m, m.importCmd(*f)
	}
	m.status = "Creating " + strings.ToLower(f.Title) + "…"
	return m, m.createCmd(*f)
}

func (m Model) importCmd(form createForm) tea.Cmd {
	return func() tea.Msg {
		remoteCfg, ok := m.cfg.Remotes[m.remote]
		if !ok {
			return createResultMsg{Err: fmt.Errorf("remote %q is not configured", m.remote)}
		}
		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			return createResultMsg{Err: err}
		}

		if form.Project {
			remoteProject, err := client.GetProject(context.Background(), form.fieldValue("path"))
			if err != nil {
				return createResultMsg{Err: err}
			}
			id := strings.TrimSpace(form.fieldValue("id"))
			if id == "" {
				id = service.Slug(remoteProject.Name)
			}
			existing, findErr := m.projectRepo.Find(id)
			if findErr == nil && !formBool(form, "update") {
				return createResultMsg{Err: fmt.Errorf("project %q already exists; select Update to refresh it", id)}
			}
			now := time.Now().UTC()
			project := existing
			if findErr != nil {
				project = &domain.Project{ID: id, CreatedAt: now}
			}
			project.Name = remoteProject.Name
			project.Description = remoteProject.Description
			project.GitLab = domain.ProjectGitLab{Remote: m.remote, Path: remoteProject.PathWithNamespace}
			project.UpdatedAt = now
			if err := m.projectRepo.Save(project); err != nil {
				return createResultMsg{Err: err}
			}
			return createResultMsg{Imported: true, ID: project.ID, Kind: "project", Title: project.Name, Path: project.Path}
		}

		if form.Kind == domain.KindMilestone {
			if strings.TrimSpace(remoteCfg.GroupPath) == "" {
				return createResultMsg{Err: fmt.Errorf("remote %q has no group_path", m.remote)}
			}
			iid, err := strconv.Atoi(strings.TrimSpace(form.fieldValue("iid")))
			if err != nil || iid <= 0 {
				return createResultMsg{Err: fmt.Errorf("invalid milestone IID %q", form.fieldValue("iid"))}
			}
			imp := portfolioimport.NewMilestoneGitLab(client, m.milestoneRepo)
			ms, _, err := imp.ImportByIID(context.Background(), m.remote, remoteCfg.GroupPath, iid, formBool(form, "update"), false)
			if err != nil {
				return createResultMsg{Err: err}
			}
			return createResultMsg{Imported: true, ID: ms.ID, Kind: domain.KindMilestone, Title: ms.Title, Path: ms.Path}
		}

		imp := portfolioimport.NewGitLab(client, m.itemsRepo, m.projectRepo, m.milestoneRepo)
		opts := portfolioimport.GitLabOptions{
			RemoteName: m.remote,
			GroupPath:  remoteCfg.GroupPath,
			Update:     formBool(form, "update"),
		}
		var results []portfolioimport.Result
		switch form.Kind {
		case domain.KindIssue:
			project, err := m.projectRepo.Find(form.fieldValue("project"))
			if err != nil {
				return createResultMsg{Err: err}
			}
			if strings.TrimSpace(project.GitLab.Path) == "" {
				return createResultMsg{Err: fmt.Errorf("project %s has no gitlab.path", project.ID)}
			}
			opts.ProjectID = project.ID
			opts.ProjectPath = project.GitLab.Path
			results, err = imp.ImportIssue(context.Background(), form.fieldValue("iid"), opts)
			if err != nil {
				return createResultMsg{Err: err}
			}
		case domain.KindEpic:
			opts.WithChildren = formBool(form, "children")
			results, err = imp.ImportEpic(context.Background(), form.fieldValue("iid"), opts)
			if err != nil {
				return createResultMsg{Err: err}
			}
		default:
			return createResultMsg{Err: fmt.Errorf("unsupported import kind %q", form.Kind)}
		}

		if len(results) == 0 {
			return createResultMsg{Err: fmt.Errorf("GitLab import returned no result")}
		}
		// Prefer the explicitly requested root item; recursive epic imports may
		// contain additional child results.
		result := results[0]
		for _, candidate := range results {
			if candidate.Kind == form.Kind && candidate.LocalID != "" {
				result = candidate
				break
			}
		}
		return createResultMsg{Imported: true, ID: result.LocalID, Kind: result.Kind, Title: result.Title, Path: result.Path}
	}
}

func (m Model) createCmd(form createForm) tea.Cmd {
	return func() tea.Msg {
		if err := form.validate(); err != nil {
			return createResultMsg{Err: err}
		}

		if form.Project {
			name := form.fieldValue("name")
			id := form.fieldValue("id")
			if id == "" {
				id = service.Slug(name)
			}
			if id == "" {
				return createResultMsg{Err: fmt.Errorf("project ID is empty")}
			}
			repo := m.projectRepo
			if _, err := repo.Find(id); err == nil {
				return createResultMsg{Err: fmt.Errorf("project %q already exists", id)}
			}
			now := time.Now().UTC()
			project := &domain.Project{
				ID: id, Name: name,
				GitLab:    domain.ProjectGitLab{Remote: form.fieldValue("remote"), Path: form.fieldValue("gitlab_path")},
				Defaults:  domain.ProjectDefaults{IssueTemplate: form.fieldValue("issue_template"), Labels: splitCSV(form.fieldValue("labels")), Assignees: splitCSV(form.fieldValue("assignees"))},
				Authoring: domain.ProjectAuthoring{Workspace: form.fieldValue("workspace"), AgentsFile: form.fieldValue("agents_file"), Ref: form.fieldValue("authoring_ref")},
				Owners:    splitCSV(form.fieldValue("owners")), CreatedAt: now, UpdatedAt: now,
			}
			if err := repo.Save(project); err != nil {
				return createResultMsg{Err: err}
			}
			return createResultMsg{ID: project.ID, Kind: "project", Title: project.Name, Path: project.Path}
		}

		if form.Kind == domain.KindMilestone {
			title := form.fieldValue("title")
			slug := service.Slug(title)
			if _, err := m.milestoneRepo.Find(slug); err == nil {
				return createResultMsg{Err: fmt.Errorf("milestone %q already exists", slug)}
			}
			now := time.Now().UTC()
			milestone := &domain.Milestone{ID: service.NewMilestoneID(), Slug: slug, Title: title, State: "active", StartDate: form.fieldValue("start_date"), DueDate: form.fieldValue("due_date"), CreatedAt: now, UpdatedAt: now}
			if err := m.milestoneRepo.Save(milestone); err != nil {
				return createResultMsg{Err: err}
			}
			return createResultMsg{ID: milestone.ID, Kind: domain.KindMilestone, Title: milestone.Title, Path: milestone.Path}
		}

		item, err := m.itemService.Create(service.CreateInput{
			Kind: form.Kind, Title: form.fieldValue("title"), Project: form.fieldValue("project"),
			Parent: form.fieldValue("parent"), Milestone: form.fieldValue("milestone"), Template: form.fieldValue("template"),
			Weight: mustWeight(form.fieldValue("weight")), Labels: splitCSV(form.fieldValue("labels")),
			Description: form.Description,
		})
		if err != nil {
			return createResultMsg{Err: err}
		}
		assignees := splitCSV(form.fieldValue("assignees"))
		if len(assignees) > 0 {
			item.Assignees = assignees
		}
		if item.Kind == domain.KindIssue {
			item.Status = form.fieldValue("status")
		}
		item.UpdatedAt = time.Now().UTC()
		if err := m.itemsRepo.Save(item); err != nil {
			return createResultMsg{Err: err}
		}
		return createResultMsg{ID: item.ID, Kind: item.Kind, Title: item.Title, Path: item.Path}
	}
}

func parseWeight(raw string) (*int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	weight, err := strconv.Atoi(raw)
	if err != nil || weight < 0 {
		return nil, fmt.Errorf("weight must be a non-negative integer")
	}
	return &weight, nil
}

func mustWeight(raw string) *int {
	weight, _ := parseWeight(raw)
	return weight
}

func weightValue(weight *int) string {
	if weight == nil {
		return ""
	}
	return strconv.Itoa(*weight)
}

func splitCSV(s string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range strings.Split(s, ",") {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func (m Model) handleCreatedKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.justCreated == nil {
		return m, nil
	}
	switch msg.String() {
	case "e":
		path := m.justCreated.Path
		m.justCreated = nil
		if path == "" {
			m.status = "Created item has no local file"
			return m, nil
		}
		return m, editor.Open(path, 0)
	case "enter":
		m.justCreated = nil
		return m, nil
	case "esc":
		m.justCreated = nil
		return m, nil
	}
	return m, nil
}

func (m *Model) selectID(id string) {
	for i, r := range m.rows {
		if r.ID == id {
			m.cursor = i
			m.detailOffset = 0
			return
		}
	}
}

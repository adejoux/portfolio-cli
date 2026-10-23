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

	"github.com/adejoux/portfolio-cli/internal/authoring"
	"github.com/adejoux/portfolio-cli/internal/completion"
	"github.com/adejoux/portfolio-cli/internal/domain"
	portfolioimport "github.com/adejoux/portfolio-cli/internal/importer"
	"github.com/adejoux/portfolio-cli/internal/llm"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/adejoux/portfolio-cli/internal/service"
	"github.com/adejoux/portfolio-cli/internal/usercache"
)

type createFieldKind int

const (
	createText createFieldKind = iota
	createCompletion
	createSelect
	createPicker
)

type createOption struct {
	Label       string
	Value       string
	Description string
	SearchText  string
}

type createField struct {
	Key             string
	Label           string
	Kind            createFieldKind
	Value           string
	Options         []createOption
	Selected        int
	Required        bool
	Hint            string
	Input           textinput.Model
	Candidates      []createOption
	Suggestions     []createOption
	SuggestPos      int
	CompletionWhole bool
}

type pickerState struct {
	FieldIndex int
	Query      textinput.Model
	Filtered   []int
	Cursor     int
}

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

type llmAssistantState struct {
	Prompt          textinput.Model
	Mode            int
	Busy            bool
	Proposal        *authoring.Proposal
	Error           string
	UseContext      bool
	Context         authoring.ContextResult
	ShowContext     bool
	ContextMetadata []authoring.ContextMetadata
	Warnings        []string
	ContextProject  string
	Evidence        string
	Started         time.Time
	Stage           string
	Generated       string
	Bytes           int
	Reasoning       string
	ReasoningBytes  int
	ShowReasoning   bool
	Cancel          context.CancelFunc
	Events          chan tea.Msg
}

type llmProgressMsg struct{ progress llm.Progress }
type llmCancelledMsg struct{}
type llmDraftMsg struct {
	proposal authoring.Proposal
	context  []authoring.ContextMetadata
	warnings []string
	err      error
}

type llmContextMsg struct {
	result authoring.ContextResult
}

type assigneeNamesRefreshedMsg struct {
	count int
	err   error
}

type createResultMsg struct {
	ID       string
	Kind     domain.Kind
	Title    string
	Path     string
	Imported bool
	Err      error
}

type editResultMsg struct {
	ID    string
	Kind  domain.Kind
	Title string
	Path  string
	Err   error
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

func yesNoOptions(noLabel, yesLabel string) []createOption {
	return []createOption{
		{Label: noLabel, Value: "false"},
		{Label: yesLabel, Value: "true"},
	}
}

func formBool(form createForm, key string) bool {
	return strings.EqualFold(strings.TrimSpace(form.fieldValue(key)), "true")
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

func completionField(key, label, hint string, candidates []string) createField {
	options := make([]createOption, 0, len(candidates))
	for _, candidate := range candidates {
		options = append(options, createOption{Label: candidate, Value: candidate, SearchText: candidate})
	}
	return completionOptionsField(key, label, hint, options, false)
}

func completionOptionsField(key, label, hint string, candidates []createOption, whole bool) createField {
	return createField{
		Key:             key,
		Label:           label,
		Kind:            createCompletion,
		Hint:            hint,
		Candidates:      candidates,
		CompletionWhole: whole,
	}
}

func pathCompletionField(key, label, hint string, candidates []string) createField {
	options := make([]createOption, 0, len(candidates))
	for _, candidate := range candidates {
		options = append(options, createOption{Label: candidate, Value: candidate, SearchText: candidate})
	}
	return completionOptionsField(key, label, hint, options, true)
}

func (m Model) projectPathCandidates() []string {
	seen := map[string]string{}
	add := func(path string, includePrefixes bool) {
		path = strings.TrimSpace(strings.Trim(path, "/"))
		if path == "" {
			return
		}
		seen[strings.ToLower(path)] = path
		if !includePrefixes {
			return
		}
		parts := strings.Split(path, "/")
		for i := 1; i < len(parts); i++ {
			prefix := strings.Join(parts[:i], "/") + "/"
			key := strings.ToLower(prefix)
			if _, ok := seen[key]; !ok {
				seen[key] = prefix
			}
		}
	}
	for _, project := range m.gitlabProjects {
		add(project.PathWithNamespace, true)
	}
	for _, project := range m.projects {
		add(project.GitLab.Path, true)
	}
	if remoteCfg, ok := m.cfg.Remotes[m.remote]; ok {
		group := strings.TrimSpace(strings.Trim(remoteCfg.GroupPath, "/"))
		if group != "" {
			seen[strings.ToLower(group+"/")] = group + "/"
		}
	}
	out := sortedCandidateValues(seen)
	sort.SliceStable(out, func(i, j int) bool {
		// Prefixes first when one is the parent of another, then lexical.
		li, lj := strings.ToLower(out[i]), strings.ToLower(out[j])
		if strings.HasPrefix(lj, li) != strings.HasPrefix(li, lj) {
			return strings.HasPrefix(lj, li)
		}
		return li < lj
	})
	return out
}

func (m Model) localLabelCandidates() []string {
	snap := service.Snapshot{
		Epics: m.epics, Issues: m.issues, Projects: m.projects, Milestones: m.milestones, Index: m.portfolioIndex,
	}
	options := completion.LabelOptions(snap)
	out := make([]string, 0, len(options))
	for _, option := range options {
		out = append(out, option.Value)
	}
	return out
}

func (m Model) refreshAssigneeNamesCmd() tea.Cmd {
	cfg := m.cfg
	remoteName := strings.TrimSpace(m.remote)
	usernames := map[string]string{}
	add := func(values []string) {
		for _, value := range values {
			username := strings.TrimSpace(strings.TrimPrefix(value, "@"))
			if username == "" {
				continue
			}
			key := strings.ToLower(username)
			if _, ok := usernames[key]; !ok {
				usernames[key] = username
			}
		}
	}
	for _, item := range m.epics {
		add(item.Assignees)
	}
	for _, item := range m.issues {
		add(item.Assignees)
	}
	for _, project := range m.projects {
		add(project.Defaults.Assignees)
		add(project.Owners)
	}

	return func() tea.Msg {
		if remoteName == "" || len(usernames) == 0 {
			return assigneeNamesRefreshedMsg{}
		}
		remoteCfg, ok := cfg.Remotes[remoteName]
		if !ok || !strings.EqualFold(remoteCfg.Type, "gitlab") {
			return assigneeNamesRefreshedMsg{}
		}

		cache := usercache.NewStore(cfg.Storage.Root)
		directory, err := cache.Load(remoteName)
		if err != nil {
			directory = usercache.Directory{Version: usercache.Version, Users: map[string]usercache.User{}}
		}
		cutoff := time.Now().UTC().Add(-24 * time.Hour)
		list := make([]string, 0, len(usernames))
		for key, username := range usernames {
			if cached, ok := directory.Users[key]; ok && strings.TrimSpace(cached.Name) != "" && cached.FetchedAt.After(cutoff) {
				continue
			}
			list = append(list, username)
		}
		if len(list) == 0 {
			return assigneeNamesRefreshedMsg{}
		}

		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			return assigneeNamesRefreshedMsg{err: err}
		}
		sort.SliceStable(list, func(i, j int) bool {
			return strings.ToLower(list[i]) < strings.ToLower(list[j])
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		resolved, err := client.LookupUsers(ctx, list)
		if err != nil {
			return assigneeNamesRefreshedMsg{err: err}
		}
		cached := make([]usercache.User, 0, len(resolved))
		now := time.Now().UTC()
		for _, user := range resolved {
			cached = append(cached, usercache.User{Username: user.Username, Name: user.Name, FetchedAt: now})
		}
		if err := cache.Upsert(remoteName, cached); err != nil {
			return assigneeNamesRefreshedMsg{err: err}
		}
		return assigneeNamesRefreshedMsg{count: len(cached)}
	}
}

func (m *Model) refreshAssigneeCompletionFields() {
	if m == nil || m.createForm == nil {
		return
	}
	candidates := m.localAssigneeCandidates()
	for i := range m.createForm.Fields {
		field := &m.createForm.Fields[i]
		if field.Kind != createCompletion || (field.Key != "assignees" && field.Key != "owners") {
			continue
		}
		field.Candidates = append([]createOption(nil), candidates...)
		refreshCompletion(field)
	}
}

func (m Model) localAssigneeCandidates() []createOption {
	users := map[string]usercache.User{}
	if directory, err := usercache.NewStore(m.cfg.Storage.Root).Load(m.remote); err == nil {
		users = directory.Users
	}
	snap := service.Snapshot{
		Epics: m.epics, Issues: m.issues, Projects: m.projects, Milestones: m.milestones, Users: users, Index: m.portfolioIndex,
	}
	return completionCreateOptions(completion.UserOptions(snap))
}

func (m *Model) reloadCachedAssigneeNames() {
	m.assigneeNames = map[string]string{}
	directory, err := usercache.NewStore(m.cfg.Storage.Root).Load(m.remote)
	if err != nil {
		return
	}
	for key, user := range directory.Users {
		username := strings.TrimSpace(user.Username)
		if username == "" {
			username = strings.TrimSpace(key)
		}
		if username == "" {
			continue
		}
		m.assigneeNames[strings.ToLower(username)] = strings.TrimSpace(user.Name)
	}
}

func completionCreateOptions(options []completion.Option) []createOption {
	out := make([]createOption, 0, len(options))
	for _, option := range options {
		out = append(out, createOption{
			Label: option.Label, Value: option.Value, Description: option.Description, SearchText: option.SearchText,
		})
	}
	return out
}

func sortedCandidateValues(seen map[string]string) []string {
	out := make([]string, 0, len(seen))
	for _, value := range seen {
		out = append(out, value)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i]) < strings.ToLower(out[j])
	})
	return out
}

func refreshCompletion(field *createField) {
	if field == nil || field.Kind != createCompletion {
		return
	}
	value := field.Input.Value()
	token := currentCompletionToken(value)
	if field.CompletionWhole {
		token = strings.TrimSpace(value)
	}
	field.Suggestions = field.Suggestions[:0]
	if token == "" {
		field.SuggestPos = 0
		return
	}

	type ranked struct {
		option createOption
		score  int
	}
	var matches []ranked
	tokenLower := strings.ToLower(token)
	used := completionValuesBeforeCurrent(value)
	if field.CompletionWhole {
		used = map[string]struct{}{}
	}
	for _, candidate := range field.Candidates {
		if _, exists := used[strings.ToLower(candidate.Value)]; exists {
			continue
		}
		searchText := strings.TrimSpace(candidate.SearchText)
		if searchText == "" {
			searchText = candidate.Label + " " + candidate.Value
		}
		score, matched := fuzzyScoreFields(tokenLower,
			fuzzyField{Value: candidate.Label, Weight: 3},
			fuzzyField{Value: candidate.Value, Weight: 2},
			fuzzyField{Value: candidate.Description, Weight: 1},
			fuzzyField{Value: searchText, Weight: 1},
		)
		if !matched {
			continue
		}
		matches = append(matches, ranked{option: candidate, score: score})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return strings.ToLower(matches[i].option.Label) < strings.ToLower(matches[j].option.Label)
	})
	const maxSuggestions = 6
	for i, match := range matches {
		if i >= maxSuggestions {
			break
		}
		field.Suggestions = append(field.Suggestions, match.option)
	}
	if field.SuggestPos >= len(field.Suggestions) {
		field.SuggestPos = 0
	}
}

func currentCompletionToken(value string) string {
	if i := strings.LastIndex(value, ","); i >= 0 {
		value = value[i+1:]
	}
	return strings.TrimSpace(value)
}

func completionValuesBeforeCurrent(value string) map[string]struct{} {
	used := map[string]struct{}{}
	parts := strings.Split(value, ",")
	if len(parts) <= 1 {
		return used
	}
	for _, part := range parts[:len(parts)-1] {
		part = strings.TrimSpace(strings.TrimPrefix(part, "@"))
		if part != "" {
			used[strings.ToLower(part)] = struct{}{}
		}
	}
	return used
}

func acceptCompletion(field *createField) bool {
	if field == nil || len(field.Suggestions) == 0 {
		return false
	}
	selected := field.Suggestions[field.SuggestPos].Value
	value := field.Input.Value()
	prefix := ""
	if !field.CompletionWhole {
		if i := strings.LastIndex(value, ","); i >= 0 {
			prefix = strings.TrimSpace(value[:i+1])
			if prefix != "" {
				prefix += " "
			}
		}
	}
	field.Input.SetValue(prefix + selected)
	field.Input.CursorEnd()
	field.Value = field.Input.Value()
	field.Suggestions = nil
	field.SuggestPos = 0
	return true
}

func selectField(key, label string, options []createOption, value string, required bool) createField {
	f := createField{Key: key, Label: label, Kind: createSelect, Options: options, Required: required}
	for i, o := range options {
		if o.Value == value {
			f.Selected = i
			return f
		}
	}
	if len(options) > 0 {
		f.Selected = 0
	}
	return f
}

func pickerField(key, label string, options []createOption, value string, required bool) createField {
	f := createField{Key: key, Label: label, Kind: createPicker, Options: options, Required: required}
	for i, o := range options {
		if o.Value == value {
			f.Selected = i
			return f
		}
	}
	if len(options) > 0 {
		f.Selected = 0
	}
	return f
}

func prepareCreateForm(f *createForm) tea.Cmd {
	if f == nil || len(f.Fields) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for i := range f.Fields {
		field := &f.Fields[i]
		if field.Kind != createText && field.Kind != createCompletion {
			continue
		}
		ti := textinput.New()
		ti.Prompt = ""
		ti.Placeholder = field.Hint
		ti.SetValue(field.Value)
		ti.CharLimit = 0
		ti.SetWidth(48)
		field.Input = ti
	}
	cmd := focusCreateField(f)
	if cmd != nil {
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

func focusCreateField(f *createForm) tea.Cmd {
	if f == nil || len(f.Fields) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for i := range f.Fields {
		field := &f.Fields[i]
		if field.Kind != createText && field.Kind != createCompletion {
			continue
		}
		if i == f.Cursor && f.Picker == nil {
			cmds = append(cmds, field.Input.Focus())
		} else {
			field.Input.Blur()
		}
	}
	return tea.Batch(cmds...)
}

func moveCreateCursor(f *createForm, delta int) tea.Cmd {
	if f == nil || len(f.Fields) == 0 {
		return nil
	}
	f.Cursor = (f.Cursor + delta + len(f.Fields)) % len(f.Fields)
	return focusCreateField(f)
}

func openFieldPicker(f *createForm) tea.Cmd {
	if f == nil || f.Cursor < 0 || f.Cursor >= len(f.Fields) {
		return nil
	}
	field := &f.Fields[f.Cursor]
	if field.Kind != createPicker {
		return nil
	}
	q := textinput.New()
	q.Prompt = ""
	q.Placeholder = "type to filter…"
	q.CharLimit = 0
	q.SetWidth(52)
	ps := &pickerState{FieldIndex: f.Cursor, Query: q}
	f.Picker = ps
	filterPicker(f)
	return ps.Query.Focus()
}

func filterPicker(f *createForm) {
	if f == nil || f.Picker == nil {
		return
	}
	ps := f.Picker
	field := &f.Fields[ps.FieldIndex]
	query := strings.ToLower(strings.TrimSpace(ps.Query.Value()))
	ps.Filtered = ps.Filtered[:0]
	type rankedOption struct{ index, score int }
	ranked := make([]rankedOption, 0, len(field.Options))
	for i, option := range field.Options {
		score, matched := fuzzyScoreFields(query,
			fuzzyField{Value: option.Label, Weight: 3},
			fuzzyField{Value: option.Value, Weight: 2},
			fuzzyField{Value: option.Description, Weight: 1},
			fuzzyField{Value: option.SearchText, Weight: 1},
		)
		if matched {
			ranked = append(ranked, rankedOption{index: i, score: score})
		}
	}
	if query != "" {
		sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	}
	for _, option := range ranked {
		ps.Filtered = append(ps.Filtered, option.index)
	}
	if ps.Cursor >= len(ps.Filtered) {
		ps.Cursor = max(0, len(ps.Filtered)-1)
	}
}

func projectOptions(items []*domain.Project, remote string, mappedOnly bool) []createOption {
	filtered := items
	if mappedOnly {
		filtered = make([]*domain.Project, 0, len(items))
		for _, project := range items {
			if project == nil || strings.TrimSpace(project.GitLab.Path) == "" {
				continue
			}
			if project.GitLab.Remote != "" && project.GitLab.Remote != remote {
				continue
			}
			filtered = append(filtered, project)
		}
	}
	options := completionCreateOptions(completion.ProjectOptions(filtered))
	// Preserve the TUI's compact ID hint while sharing canonical search/value metadata.
	for i := range options {
		if options[i].Value != "" && !strings.Contains(options[i].Label, "("+options[i].Value+")") {
			options[i].Label += "  (" + options[i].Value + ")"
		}
	}
	return options
}

func epicOptions(items []*domain.WorkItem) []createOption {
	return completionCreateOptions(completion.EpicOptions(items))
}

func milestoneOptions(items []*domain.Milestone) []createOption {
	return completionCreateOptions(completion.MilestoneOptions(items))
}

func (m Model) issueStatusOptions() []createOption {
	names := []string{"To do", "In progress", "Done", "Won't do", "Duplicate"}
	seen := map[string]bool{}
	var out []createOption
	for _, status := range m.boardStatuses {
		name := strings.TrimSpace(status.Name)
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		out = append(out, createOption{Label: name, Value: name})
	}
	for _, name := range names {
		if seen[strings.ToLower(name)] {
			continue
		}
		out = append(out, createOption{Label: name, Value: name})
	}
	return out
}

func templateOptions(root, dir string) []createOption {
	return completionCreateOptions(completion.TemplateOptions(root, dir))
}

func epicIDForRef(epics []*domain.WorkItem, ref string) string {
	if ref == "" {
		return ""
	}
	for _, e := range epics {
		if e.ID == ref || e.Slug == ref || strings.EqualFold(e.Title, ref) {
			return e.ID
		}
	}
	return ""
}

func milestoneIDForRef(items []*domain.Milestone, ref string) string {
	if ref == "" {
		return ""
	}
	for _, milestone := range items {
		if milestone.ID == ref || milestone.Slug == ref || strings.EqualFold(milestone.Title, ref) {
			return milestone.ID
		}
	}
	return ""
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

// startEpicSynthesis enters the existing proposal review flow; no changes are saved.
func (m Model) startEpicSynthesis() (tea.Model, tea.Cmd) {
	f := m.createForm
	if f == nil || !f.Editing || f.Kind != domain.KindEpic {
		return m, nil
	}
	if !m.llmStatus.Available {
		m.status = "Writing assistant unavailable"
		return m, nil
	}
	if strings.TrimSpace(f.Description) != "" {
		m.status = "Epic already has a description; synthesis skipped"
		return m, nil
	}
	evidence, count, projects := m.epicEvidence(f.OriginalID)
	if count == 0 {
		m.status = "No linked issues found for epic synthesis"
		return m, nil
	}
	for i := range f.Fields {
		if f.Fields[i].Kind == createText || f.Fields[i].Kind == createCompletion {
			f.Fields[i].Input.Blur()
		}
	}
	prompt := textinput.New()
	prompt.Prompt = ""
	prompt.Placeholder = "Optional synthesis instructions"
	prompt.CharLimit = 0
	prompt.SetWidth(60)
	f.Assistant = &llmAssistantState{Prompt: prompt, Evidence: evidence, UseContext: false}
	m.status = fmt.Sprintf("Synthesizing from %d issues across %d projects", count, projects)
	return m, f.Assistant.Prompt.Focus()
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
		return m, f.Assistant.Prompt.Focus()
	}

	if field.Kind == createText || field.Kind == createCompletion {
		var cmd tea.Cmd
		field.Input, cmd = field.Input.Update(msg)
		field.Value = field.Input.Value()
		if field.Kind == createCompletion {
			refreshCompletion(field)
		}
		return m, cmd
	}
	return m, nil
}

var llmModes = []authoring.Mode{
	authoring.ModeGenerate, authoring.ModeImprove, authoring.ModeComplete,
	authoring.ModeShorten, authoring.ModeAcceptance,
}

func (m Model) handleLLMAssistantKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.createForm
	if f == nil || f.Assistant == nil {
		return m, nil
	}
	a := f.Assistant
	switch msg.String() {
	case "ctrl+r":
		a.ShowReasoning = !a.ShowReasoning
		return m, nil
	case "ctrl+p":
		if a.Proposal == nil && !a.Busy {
			a.ContextProject = m.nextAuthoringProject(a.ContextProject)
		}
		return m, nil
	case "ctrl+t":
		if a.Proposal == nil && !a.Busy {
			a.UseContext = !a.UseContext
		}
		return m, nil
	case "ctrl+v":
		if a.Proposal == nil && !a.Busy {
			a.Busy = true
			m.status = "Loading AGENTS.md context…"
			return m, m.llmContextCmd(a.ContextProject)
		}
		return m, nil
	case "esc":
		if a.Busy && a.Cancel != nil {
			a.Cancel()
			a.Cancel = nil
			a.Busy = false
			a.Events = nil
			m.busy = false
			m.status = "LLM generation cancelled"
			return m, nil
		}
		if a.ShowContext {
			a.ShowContext = false
			return m, nil
		}
		f.Assistant = nil
		return m, focusCreateField(f)
	case "left":
		if a.Proposal == nil && !a.Busy {
			a.Mode = (a.Mode - 1 + len(llmModes)) % len(llmModes)
		}
		return m, nil
	case "right":
		if a.Proposal == nil && !a.Busy {
			a.Mode = (a.Mode + 1) % len(llmModes)
		}
		return m, nil
	case "1":
		if a.Proposal != nil {
			m.applyLLMProposal(true, false, false)
			return m, nil
		}
	case "2":
		if a.Proposal != nil {
			m.applyLLMProposal(false, true, false)
			return m, nil
		}
	case "3":
		if a.Proposal != nil {
			m.applyLLMProposal(false, false, true)
			return m, nil
		}
	case "enter":
		if a.Proposal != nil {
			m.applyLLMProposal(true, true, true)
			return m, nil
		}
		if a.Busy {
			return m, nil
		}
		if strings.TrimSpace(a.Prompt.Value()) == "" && strings.TrimSpace(f.fieldValue("title")) == "" && strings.TrimSpace(f.Description) == "" && a.Evidence == "" {
			a.Error = "Add an instruction or an existing title first"
			return m, nil
		}
		a.Busy, a.Error, m.busy = true, "", true
		ctx, cancel := context.WithCancel(context.Background())
		a.Cancel = cancel
		a.Events = make(chan tea.Msg, 128)
		a.Started = time.Now()
		a.Stage = "preparing"
		a.Generated = ""
		a.Bytes = 0
		a.Reasoning = ""
		a.ReasoningBytes = 0
		a.ShowReasoning = true
		m.status = "Drafting with writing assistant…"
		return m, tea.Batch(m.llmDraftCmd(*f, llmModes[a.Mode], ctx, a.Events), waitLLMEvent(a.Events))
	}
	if a.Proposal == nil && !a.Busy {
		var cmd tea.Cmd
		a.Prompt, cmd = a.Prompt.Update(msg)
		return m, cmd
	}
	return m, nil
}

func waitLLMEvent(events <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-events
		if !ok {
			return llmCancelledMsg{}
		}
		return msg
	}
}

func (m Model) llmDraftCmd(form createForm, mode authoring.Mode, ctx context.Context, events chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		if form.Assistant.Evidence != "" {
			mode = authoring.ModeSynthesize
		}
		useContext := form.Assistant.UseContext
		report := func(p llm.Progress) {
			select {
			case events <- llmProgressMsg{progress: p}:
			default:
			}
		}
		ctx = llm.WithProgress(ctx, report)
		result, err := m.authoring.DraftResult(ctx, authoring.Request{
			Mode: mode, Kind: form.Kind, Instruction: form.Assistant.Prompt.Value(), Evidence: form.Assistant.Evidence,
			Title: form.fieldValue("title"), Description: form.Description,
			Project: form.fieldValue("project"), Parent: form.fieldValue("parent"),
			Milestone: form.fieldValue("milestone"), Template: form.fieldValue("template"),
			Labels: splitCSV(form.fieldValue("labels")), AllowedLabels: m.localLabelCandidates(),
			UseAgentsContext: &useContext, ContextProject: form.Assistant.ContextProject,
		})
		select {
		case events <- llmDraftMsg{proposal: result.Proposal, context: result.Context, warnings: result.Warnings, err: err}:
		case <-ctx.Done():
		}
		close(events)
		return llmCancelledMsg{}
	}
}

func (m Model) nextAuthoringProject(current string) string {
	values := []string{""}
	for _, project := range m.projects {
		values = append(values, project.ID)
	}
	for i, value := range values {
		if value == current {
			return values[(i+1)%len(values)]
		}
	}
	return values[0]
}

func (m Model) llmContextCmd(project string) tea.Cmd {
	return func() tea.Msg { return llmContextMsg{result: m.authoring.Context(context.Background(), project)} }
}

func (m *Model) applyLLMProposal(title, description, labels bool) {
	f := m.createForm
	if f == nil || f.Assistant == nil || f.Assistant.Proposal == nil {
		return
	}
	p := f.Assistant.Proposal
	if title && p.Title != "" && f.Assistant.Evidence == "" {
		setPreparedFormValue(f, "title", p.Title)
	}
	if description && p.Description != "" {
		f.Description = p.Description
	}
	if labels && f.Assistant.Evidence == "" {
		setPreparedFormValue(f, "labels", strings.Join(p.Labels, ", "))
	}
	f.Assistant = nil
	m.err = nil
	m.status = "Writing proposal applied; review before saving"
}

func setPreparedFormValue(f *createForm, key, value string) {
	for i := range f.Fields {
		field := &f.Fields[i]
		if field.Key != key {
			continue
		}
		field.Value = value
		if field.Kind == createText || field.Kind == createCompletion {
			field.Input.SetValue(value)
			if field.Kind == createCompletion {
				refreshCompletion(field)
			}
		}
		return
	}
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

func (m Model) newContextualEditForm() (*createForm, error) {
	r, ok := m.selected()
	if !ok || r.Synthetic {
		return nil, fmt.Errorf("select an item to edit")
	}
	if r.Kind == "project" {
		p, err := m.projectRepo.Find(r.ID)
		if err != nil {
			return nil, err
		}
		f := m.newProjectForm()
		f.Title = "Edit project"
		f.Editing, f.OriginalID, f.OriginalTitle, f.OriginalPath = true, p.ID, p.Name, p.Path
		setFormValue(f, "name", p.Name)
		setFormValue(f, "remote", p.GitLab.Remote)
		setFormValue(f, "gitlab_path", p.GitLab.Path)
		setFormValue(f, "issue_template", p.Defaults.IssueTemplate)
		setFormValue(f, "workspace", p.Authoring.Workspace)
		setFormValue(f, "agents_file", p.Authoring.AgentsFile)
		setFormValue(f, "authoring_ref", p.Authoring.Ref)
		setFormValue(f, "labels", strings.Join(p.Defaults.Labels, ", "))
		setFormValue(f, "assignees", strings.Join(p.Defaults.Assignees, ", "))
		setFormValue(f, "owners", strings.Join(p.Owners, ", "))
		// Project IDs are stable and intentionally not editable.
		for i := range f.Fields {
			if f.Fields[i].Key == "id" {
				f.Fields = append(f.Fields[:i], f.Fields[i+1:]...)
				break
			}
		}
		f.Context = "Edit structured project fields. Project ID remains stable."
		return f, nil
	}
	if r.Kind == domain.KindMilestone {
		ms, err := m.milestoneRepo.Find(r.ID)
		if err != nil {
			return nil, err
		}
		f := m.newMilestoneForm()
		f.Title = "Edit milestone"
		f.Editing, f.OriginalID, f.OriginalTitle, f.OriginalPath = true, ms.ID, ms.Title, ms.Path
		setFormValue(f, "title", ms.Title)
		setFormValue(f, "start_date", ms.StartDate)
		setFormValue(f, "due_date", ms.DueDate)
		f.Fields = append(f.Fields, selectField("state", "State", []createOption{{Label: "active", Value: "active"}, {Label: "closed", Value: "closed"}}, ms.State, true))
		f.Context = "Edit structured milestone fields. Description stays in the external editor."
		return f, nil
	}
	item, err := m.itemsRepo.Find(r.Kind, r.ID)
	if err != nil {
		return nil, err
	}
	var f *createForm
	if item.Kind == domain.KindIssue {
		f = m.newIssueForm(item.Project, epicIDForRef(m.epics, item.Parent), milestoneIDForRef(m.milestones, item.Milestone))
		f.Title = "Edit issue"
	} else {
		f = m.newEpicForm(epicIDForRef(m.epics, item.Parent), milestoneIDForRef(m.milestones, item.Milestone))
		f.Title = "Edit epic"
	}
	f.Editing, f.OriginalID, f.OriginalTitle, f.OriginalPath = true, item.ID, item.Title, item.Path
	f.Description = item.Description
	setFormValue(f, "title", item.Title)
	setFormValue(f, "project", item.Project)
	setFormValue(f, "parent", epicIDForRef(m.epics, item.Parent))
	setFormValue(f, "milestone", milestoneIDForRef(m.milestones, item.Milestone))
	setFormValue(f, "status", item.Status)
	setFormValue(f, "weight", weightValue(item.Weight))
	setFormValue(f, "template", item.Template)
	setFormValue(f, "labels", strings.Join(item.Labels, ", "))
	setFormValue(f, "assignees", strings.Join(item.Assignees, ", "))
	f.Fields = append(f.Fields, createField{Key: "depends_on", Label: "Depends on", Kind: createText, Value: strings.Join(item.DependsOn, ", "), Hint: "comma-separated local IDs"})
	states := []createOption{{Label: "open", Value: "open"}, {Label: "closed", Value: "closed"}}
	f.Fields = append(f.Fields, selectField("state", "State", states, item.State, true))
	f.Context = "Edit structured fields directly. Use Shift+E for the Markdown description."
	return f, nil
}

func setFormValue(f *createForm, key, value string) {
	for i := range f.Fields {
		field := &f.Fields[i]
		if field.Key != key {
			continue
		}
		if field.Kind == createSelect || field.Kind == createPicker {
			for j, option := range field.Options {
				if option.Value == value {
					field.Selected = j
					return
				}
			}
		} else {
			field.Value = value
			if field.Input.Focused() {
				field.Input.SetValue(value)
			}
		}
		return
	}
}

func (m Model) editCmd(form createForm) tea.Cmd {
	return func() tea.Msg {
		if err := form.validate(); err != nil {
			return editResultMsg{Err: err}
		}
		now := time.Now().UTC()
		if form.Project {
			p, err := m.projectRepo.Find(form.OriginalID)
			if err != nil {
				return editResultMsg{Err: err}
			}
			name := form.fieldValue("name")
			if name != p.Name {
				if _, _, err := m.itemService.RenameProject(p.ID, name); err != nil {
					return editResultMsg{Err: err}
				}
				p, err = m.projectRepo.Find(p.ID)
				if err != nil {
					return editResultMsg{Err: err}
				}
			}
			p.GitLab = domain.ProjectGitLab{Remote: form.fieldValue("remote"), Path: form.fieldValue("gitlab_path")}
			p.Defaults = domain.ProjectDefaults{IssueTemplate: form.fieldValue("issue_template"), Labels: splitCSV(form.fieldValue("labels")), Assignees: splitCSV(form.fieldValue("assignees"))}
			p.Authoring = domain.ProjectAuthoring{Workspace: form.fieldValue("workspace"), AgentsFile: form.fieldValue("agents_file"), Ref: form.fieldValue("authoring_ref")}
			p.Owners = splitCSV(form.fieldValue("owners"))
			p.UpdatedAt = now
			if err := m.projectRepo.Save(p); err != nil {
				return editResultMsg{Err: err}
			}
			return editResultMsg{ID: p.ID, Kind: "project", Title: p.Name, Path: p.Path}
		}
		if form.Kind == domain.KindMilestone {
			ms, err := m.milestoneRepo.Find(form.OriginalID)
			if err != nil {
				return editResultMsg{Err: err}
			}
			oldPath := ms.Path
			title := strings.TrimSpace(form.fieldValue("title"))
			slug := service.Slug(title)
			if title == "" || slug == "" {
				return editResultMsg{Err: fmt.Errorf("milestone title is required")}
			}
			ms.Title, ms.Slug = title, slug
			ms.StartDate = form.fieldValue("start_date")
			ms.DueDate = form.fieldValue("due_date")
			ms.State = form.fieldValue("state")
			ms.UpdatedAt = now
			if err := m.milestoneRepo.Rename(ms, oldPath); err != nil {
				return editResultMsg{Err: err}
			}
			return editResultMsg{ID: ms.ID, Kind: domain.KindMilestone, Title: ms.Title, Path: ms.Path}
		}
		item, err := m.itemsRepo.Find(form.Kind, form.OriginalID)
		if err != nil {
			return editResultMsg{Err: err}
		}
		title := strings.TrimSpace(form.fieldValue("title"))
		if title != item.Title {
			if _, err := m.itemService.RenameWorkItem(item.Kind, item.ID, title); err != nil {
				return editResultMsg{Err: err}
			}
			item, err = m.itemsRepo.Find(form.Kind, form.OriginalID)
			if err != nil {
				return editResultMsg{Err: err}
			}
		}
		if item.Kind == domain.KindIssue {
			project := form.fieldValue("project")
			if project == "" {
				return editResultMsg{Err: fmt.Errorf("project is required")}
			}
			if _, err := m.projectRepo.Find(project); err != nil {
				return editResultMsg{Err: err}
			}
			item.Project = project
			item.Status = form.fieldValue("status")
		}
		parent := form.fieldValue("parent")
		if parent == item.ID {
			return editResultMsg{Err: fmt.Errorf("an item cannot be its own parent")}
		}
		item.Parent = parent
		item.Milestone = form.fieldValue("milestone")
		item.Template = form.fieldValue("template")
		item.Weight = mustWeight(form.fieldValue("weight"))
		item.Labels = splitCSV(form.fieldValue("labels"))
		item.Description = form.Description
		item.Assignees = splitCSV(form.fieldValue("assignees"))
		item.DependsOn = splitCSV(form.fieldValue("depends_on"))
		item.State = form.fieldValue("state")
		item.UpdatedAt = now
		if err := m.itemsRepo.Save(item); err != nil {
			return editResultMsg{Err: err}
		}
		return editResultMsg{ID: item.ID, Kind: item.Kind, Title: item.Title, Path: item.Path}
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

func (m Model) renderCreateForm(width, height int) string {
	if m.createForm == nil {
		return ""
	}
	f := m.createForm
	if f.Assistant != nil {
		return m.renderLLMAssistant(width, height)
	}
	if f.Picker != nil {
		return m.renderFieldPicker(width, height)
	}
	contentW := max(28, min(88, width-8))
	lines := []string{m.styles.Title.Render(f.Title), m.styles.Muted.Render(f.Context), ""}
	for i := range f.Fields {
		field := &f.Fields[i]
		label := field.Label
		if field.Required {
			label += " *"
		}

		value := ""
		switch field.Kind {
		case createText, createCompletion:
			field.Input.SetWidth(max(18, contentW-24))
			value = field.Input.View()
		case createSelect:
			if len(field.Options) == 0 {
				value = "(no options available)"
			} else {
				value = "‹ " + field.Options[field.Selected].Label + " ›  [←/→]"
			}
		case createPicker:
			if len(field.Options) == 0 {
				value = "(no options available)"
			} else {
				value = field.Options[field.Selected].Label + "  [Enter to choose]"
			}
		}

		line := fmt.Sprintf("%-18s %s", label, value)
		if i == f.Cursor {
			line = m.renderSelectedLine(line, contentW)
		} else {
			line = "  " + truncateANSI(line, contentW-2)
		}
		lines = append(lines, line)
		if i == f.Cursor && field.Kind == createCompletion && len(field.Suggestions) > 0 {
			for suggestionIndex, suggestion := range field.Suggestions {
				prefix := "    "
				if suggestionIndex == field.SuggestPos {
					prefix = "  › "
				}
				lines = append(lines, m.styles.Muted.Render(prefix+suggestion.Label))
			}
			lines = append(lines, m.styles.Muted.Render("    ↑/↓ select   tab/enter complete"))
		}
	}

	action := "create"
	if f.Import {
		action = "import"
	} else if f.Editing {
		action = "save"
	}
	lines = append(lines, "",
		m.styles.FooterKey.Render("tab")+" next   "+
			m.styles.FooterKey.Render("shift+tab")+" previous   "+
			m.styles.FooterKey.Render("enter")+" choose/next   "+
			m.styles.FooterKey.Render("ctrl+s")+" "+action+"   "+
			func() string {
				if !f.Import && !f.Project && (f.Kind == domain.KindIssue || f.Kind == domain.KindEpic) {
					return m.styles.FooterKey.Render("ctrl+g") + " assist   "
				}
				return ""
			}()+
			m.styles.FooterKey.Render("esc")+" cancel",
	)
	if f.Editing && f.Kind == domain.KindEpic && strings.TrimSpace(f.Description) == "" {
		lines = append(lines, m.styles.Muted.Render("Ctrl+Y synthesize description from linked issues and projects"))
	}
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
}

// llmTailPreview wraps and displays the latest text, not the first lines,
// so reasoning remains useful while the model is still thinking.
func llmTailPreview(value string, width, maxRows int) string {
	if width <= 0 || maxRows <= 0 {
		return ""
	}
	rows := make([]string, 0, 32)
	for _, line := range strings.Split(value, "\n") {
		current := make([]rune, 0, width)
		for _, r := range line {
			if r == '\t' {
				r = ' '
			}
			if r < 32 || r == 127 {
				continue
			}
			current = append(current, r)
			if len(current) == width {
				rows = append(rows, string(current))
				current = current[:0]
			}
		}
		rows = append(rows, string(current))
	}
	if len(rows) > maxRows {
		rows = rows[len(rows)-maxRows:]
	}
	return strings.Join(rows, "\n")
}

func (m Model) renderLLMAssistant(width, height int) string {
	f := m.createForm
	if f == nil || f.Assistant == nil {
		return ""
	}
	a := f.Assistant
	contentW := max(28, min(88, width-8))
	lines := []string{m.styles.Title.Render("Writing assistant"), m.styles.Muted.Render("A proposal only; nothing is saved automatically."), ""}
	if a.ShowContext {
		lines = append(lines, m.styles.Title.Render("AGENTS.md context"), "")
		for _, doc := range a.Context.Documents {
			lines = append(lines, m.styles.Muted.Render(doc.Scope+" · "+doc.Source+" · "+doc.Path), cropLinesFrom(doc.Content, 0, max(2, height-len(lines)-6)), "")
		}
		if len(a.Context.Documents) == 0 {
			lines = append(lines, "No AGENTS.md context found.")
		}
		for _, warning := range a.Context.Warnings {
			lines = append(lines, m.styles.Error.Render(warning))
		}
		lines = append(lines, "", m.styles.FooterKey.Render("esc")+" back")
		return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
	}
	if a.Proposal == nil {
		if a.Evidence != "" {
			lines = append(lines, m.styles.Muted.Render("Epic synthesis: local issues and projects; title and labels preserved."))
		}
		a.Prompt.SetWidth(max(20, contentW-14))
		lines = append(lines,
			"Mode    ‹ "+string(llmModes[a.Mode])+" ›  [←/→]",
			fmt.Sprintf("Context %s  [Ctrl+T toggle, Ctrl+V preview]", map[bool]string{true: "AGENTS.md enabled", false: "disabled"}[a.UseContext]),
			fmt.Sprintf("Project %s  [Ctrl+P change]", map[bool]string{true: "global only", false: a.ContextProject}[a.ContextProject == ""]),
			"Prompt  "+a.Prompt.View(), "",
		)
		if a.Busy {
			elapsed := time.Since(a.Started).Round(time.Second)
			lines = append(lines, fmt.Sprintf("LLM: %s · %s · %d answer bytes · %d reasoning bytes", a.Stage, elapsed, a.Bytes, a.ReasoningBytes))
		}
		if a.ReasoningBytes > 0 {
			action := "show"
			if a.ShowReasoning {
				action = "hide"
			}
			lines = append(lines, "", m.styles.Muted.Render(fmt.Sprintf("Model reasoning (%d bytes)  [Ctrl+R %s]", a.ReasoningBytes, action)))
			if a.ShowReasoning {
				lines = append(lines, llmTailPreview(a.Reasoning, contentW, max(2, min(7, height/4))))
			}
		} else if a.Busy {
			lines = append(lines, m.styles.Muted.Render("No reasoning received from server yet  [Ctrl+R toggle]"))
		}
		if a.Generated != "" {
			lines = append(lines, "", m.styles.Title.Render("Answer"), llmTailPreview(a.Generated, contentW, max(2, min(6, height/5))))
		}
		if a.Busy {
			lines = append(lines, "", m.styles.FooterKey.Render("esc")+" cancel generation")
		} else {
			lines = append(lines, "", m.styles.FooterKey.Render("enter")+" generate   "+m.styles.FooterKey.Render("esc")+" cancel")
		}
	} else {
		p := a.Proposal
		if a.ReasoningBytes > 0 {
			action := "show"
			if a.ShowReasoning {
				action = "hide"
			}
			lines = append(lines, m.styles.Muted.Render(fmt.Sprintf("Model reasoning (%d bytes)  [Ctrl+R %s]", a.ReasoningBytes, action)))
			if a.ShowReasoning {
				lines = append(lines, llmTailPreview(a.Reasoning, contentW, max(2, min(5, height/5))))
			}
			lines = append(lines, "")
		}
		lines = append(lines, m.styles.Title.Render(p.Title), "", cropLinesFrom(p.Description, 0, max(4, height-11)))
		if len(p.Labels) > 0 {
			lines = append(lines, "", m.styles.Muted.Render("Labels: "+strings.Join(p.Labels, ", ")))
		}
		if len(a.ContextMetadata) > 0 {
			for _, source := range a.ContextMetadata {
				lines = append(lines, m.styles.Muted.Render("Context: "+source.Scope+" · "+source.Source+" · "+source.Path))
			}
		}
		for _, warning := range a.Warnings {
			lines = append(lines, m.styles.Error.Render(warning))
		}
		lines = append(lines, "", m.styles.FooterKey.Render("1")+" title   "+m.styles.FooterKey.Render("2")+" description   "+m.styles.FooterKey.Render("3")+" labels   "+m.styles.FooterKey.Render("enter")+" apply all   "+m.styles.FooterKey.Render("esc")+" discard")
	}
	if a.Error != "" {
		lines = append(lines, "", m.styles.Error.Render(a.Error))
	}
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
}

func (m Model) renderFieldPicker(width, height int) string {
	f := m.createForm
	if f == nil || f.Picker == nil {
		return ""
	}
	ps := f.Picker
	field := &f.Fields[ps.FieldIndex]
	contentW := max(28, min(88, width-8))
	ps.Query.SetWidth(max(20, contentW-12))

	lines := []string{
		m.styles.Title.Render("Select " + strings.ToLower(field.Label)),
		m.styles.Muted.Render("Type to filter by title, ID or metadata."),
		"",
		"Search  " + ps.Query.View(),
		"",
	}

	maxRows := max(3, height-9)
	start := 0
	if ps.Cursor >= maxRows {
		start = ps.Cursor - maxRows + 1
	}
	end := min(len(ps.Filtered), start+maxRows)
	for visibleIndex := start; visibleIndex < end; visibleIndex++ {
		optionIndex := ps.Filtered[visibleIndex]
		option := field.Options[optionIndex]
		line := option.Label
		if option.Description != "" {
			line += "  " + m.styles.Muted.Render(option.Description)
		}
		if visibleIndex == ps.Cursor {
			line = m.renderSelectedLine(line, contentW)
		} else {
			line = "  " + truncateANSI(line, contentW-2)
		}
		lines = append(lines, line)
	}
	if len(ps.Filtered) == 0 {
		lines = append(lines, m.styles.Muted.Render("  No matching options"))
	}
	lines = append(lines, "",
		m.styles.Muted.Render(fmt.Sprintf("%d / %d matches", len(ps.Filtered), len(field.Options))),
		m.styles.FooterKey.Render("type")+" filter   "+
			m.styles.FooterKey.Render("↑/↓")+" navigate   "+
			m.styles.FooterKey.Render("enter")+" select   "+
			m.styles.FooterKey.Render("esc")+" cancel",
	)
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
}

func (m Model) renderCreatedPrompt(width, height int) string {
	if m.justCreated == nil {
		return ""
	}
	c := m.justCreated
	kind := strings.ToUpper(string(c.Kind))
	if c.Kind == "project" {
		kind = "PROJECT"
	}
	lines := []string{
		m.styles.Open.Render("✓ CREATED"),
		m.styles.Title.Render(c.Title),
		m.styles.Muted.Render(kind + "  " + c.ID),
		"",
		"The structured fields are saved.",
	}
	if c.Kind != "project" {
		lines = append(lines, "Use your external editor for the Markdown description.")
	} else {
		lines = append(lines, "Use your external editor if you want to refine the project YAML.")
	}
	lines = append(lines, "", m.styles.FooterKey.Render("e")+" edit   "+m.styles.FooterKey.Render("enter")+" open/select   "+m.styles.FooterKey.Render("esc")+" close")
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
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
		return m, editorCmd(path)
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

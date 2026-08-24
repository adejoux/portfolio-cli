package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/example/portfolio-cli/internal/domain"
	portfolioimport "github.com/example/portfolio-cli/internal/importer"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
	"github.com/example/portfolio-cli/internal/service"
	"github.com/example/portfolio-cli/internal/usercache"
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
		f := m.newIssueForm("", "", m.boardMilestone)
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
		if m.issueEpicFilter != "" {
			parent = m.issueEpicFilter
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
	seen := map[string]string{}
	if m.portfolioIndex != nil {
		for _, label := range m.portfolioIndex.Labels() {
			seen[strings.ToLower(label)] = label
		}
	}
	add := func(values []string) {
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			key := strings.ToLower(value)
			if _, ok := seen[key]; !ok {
				seen[key] = value
			}
		}
	}
	for _, item := range m.epics {
		add(item.Labels)
	}
	for _, item := range m.issues {
		add(item.Labels)
	}
	for _, project := range m.projects {
		add(project.Defaults.Labels)
	}
	return sortedCandidateValues(seen)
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
	usernames := map[string]string{}
	if m.portfolioIndex != nil {
		for _, assignee := range m.portfolioIndex.Assignees() {
			username := strings.TrimSpace(strings.TrimPrefix(assignee, "@"))
			if username != "" {
				usernames[strings.ToLower(username)] = username
			}
		}
	}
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

	names := map[string]string{}
	if directory, err := usercache.NewStore(m.cfg.Storage.Root).Load(m.remote); err == nil {
		for key, user := range directory.Users {
			username := strings.TrimSpace(user.Username)
			if username == "" {
				continue
			}
			normalized := strings.ToLower(username)
			if key != "" {
				normalized = strings.ToLower(key)
			}
			if _, ok := usernames[normalized]; !ok {
				usernames[normalized] = username
			}
			names[normalized] = strings.TrimSpace(user.Name)
		}
	}

	out := make([]createOption, 0, len(usernames))
	for key, username := range usernames {
		name := strings.TrimSpace(names[key])
		label := "@" + username
		searchText := username
		if name != "" && !strings.EqualFold(name, username) {
			label = fmt.Sprintf("%s (@%s)", name, username)
			searchText = name + " " + username
		}
		out = append(out, createOption{Label: label, Value: username, SearchText: searchText})
	}
	sort.SliceStable(out, func(i, j int) bool {
		li, lj := strings.ToLower(out[i].Label), strings.ToLower(out[j].Label)
		if li == lj {
			return strings.ToLower(out[i].Value) < strings.ToLower(out[j].Value)
		}
		return li < lj
	})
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
		rank   int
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
		searchLower := strings.ToLower(searchText)
		labelLower := strings.ToLower(candidate.Label)
		valueLower := strings.ToLower(candidate.Value)
		rank := 2
		switch {
		case strings.HasPrefix(labelLower, tokenLower), strings.HasPrefix(valueLower, tokenLower), strings.HasPrefix(searchLower, tokenLower):
			rank = 0
		case strings.Contains(labelLower, tokenLower), strings.Contains(valueLower, tokenLower), strings.Contains(searchLower, tokenLower):
			rank = 1
		case fuzzyContains(searchLower, tokenLower):
			rank = 2
		default:
			continue
		}
		matches = append(matches, ranked{option: candidate, rank: rank})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].rank != matches[j].rank {
			return matches[i].rank < matches[j].rank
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
	for i, option := range field.Options {
		haystack := strings.ToLower(strings.Join([]string{option.Label, option.Value, option.Description, option.SearchText}, " "))
		if query == "" || fuzzyContains(haystack, query) {
			ps.Filtered = append(ps.Filtered, i)
		}
	}
	if ps.Cursor >= len(ps.Filtered) {
		ps.Cursor = max(0, len(ps.Filtered)-1)
	}
}

func fuzzyContains(haystack, needle string) bool {
	haystack = strings.ToLower(haystack)
	needle = strings.ToLower(strings.TrimSpace(needle))
	if needle == "" || strings.Contains(haystack, needle) {
		return true
	}
	// Lightweight subsequence match: "auth api" can still find a long label
	// without adding another dependency to the TUI.
	hi := 0
	for _, r := range needle {
		if r == ' ' {
			continue
		}
		found := false
		for hi < len(haystack) {
			if rune(haystack[hi]) == r {
				hi++
				found = true
				break
			}
			hi++
		}
		if !found {
			return false
		}
	}
	return true
}

func projectOptions(items []*domain.Project, remote string, mappedOnly bool) []createOption {
	out := make([]createOption, 0, len(items))
	for _, p := range items {
		if mappedOnly {
			if strings.TrimSpace(p.GitLab.Path) == "" {
				continue
			}
			if p.GitLab.Remote != "" && p.GitLab.Remote != remote {
				continue
			}
		}
		out = append(out, createOption{
			Label:       p.Name + "  (" + p.ID + ")",
			Value:       p.ID,
			Description: p.GitLab.Path,
			SearchText:  strings.Join([]string{p.Name, p.ID, p.GitLab.Path}, " "),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Label) < strings.ToLower(out[j].Label) })
	return out
}

func epicOptions(items []*domain.WorkItem) []createOption {
	out := make([]createOption, 0, len(items))
	for _, e := range items {
		out = append(out, createOption{Label: e.Title, Value: e.ID, SearchText: strings.Join([]string{e.ID, e.Slug, e.Title}, " ")})
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Label) < strings.ToLower(out[j].Label) })
	return out
}

func milestoneOptions(items []*domain.Milestone) []createOption {
	out := make([]createOption, 0, len(items))
	for _, milestone := range items {
		out = append(out, createOption{Label: milestone.Title, Value: milestone.ID, SearchText: strings.Join([]string{milestone.ID, milestone.Slug, milestone.Title, milestone.State}, " ")})
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Label) < strings.ToLower(out[j].Label) })
	return out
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
	entries, err := os.ReadDir(filepath.Join(root, dir))
	if err != nil {
		return nil
	}
	var out []createOption
	for _, entry := range entries {
		if entry.IsDir() || strings.ToLower(filepath.Ext(entry.Name())) != ".md" {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		out = append(out, createOption{Label: name, Value: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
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

	if f.Picker != nil {
		return m.handlePickerKey(msg)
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
				GitLab:   domain.ProjectGitLab{Remote: form.fieldValue("remote"), Path: form.fieldValue("gitlab_path")},
				Defaults: domain.ProjectDefaults{IssueTemplate: form.fieldValue("issue_template"), Labels: splitCSV(form.fieldValue("labels")), Assignees: splitCSV(form.fieldValue("assignees"))},
				Owners:   splitCSV(form.fieldValue("owners")), CreatedAt: now, UpdatedAt: now,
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
			Labels: splitCSV(form.fieldValue("labels")),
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
	setFormValue(f, "title", item.Title)
	setFormValue(f, "project", item.Project)
	setFormValue(f, "parent", epicIDForRef(m.epics, item.Parent))
	setFormValue(f, "milestone", milestoneIDForRef(m.milestones, item.Milestone))
	setFormValue(f, "status", item.Status)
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
		item.Labels = splitCSV(form.fieldValue("labels"))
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
			line = m.styles.Selected.Width(contentW).Render("▌ " + truncateANSI(line, contentW-2))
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
			m.styles.FooterKey.Render("esc")+" cancel",
	)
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
			line = m.styles.Selected.Width(contentW).Render("▌ " + truncateANSI(line, contentW-2))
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

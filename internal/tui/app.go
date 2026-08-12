package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
	"github.com/example/portfolio-cli/internal/portfolio"
	portfoliosync "github.com/example/portfolio-cli/internal/sync"
)

type Page int

const (
	PagePortfolio Page = iota
	PageMilestones
	PageProjects
	PageSync
)

type Options struct {
	ConfigPath string
	Remote     string
}

type Model struct {
	cfg        config.Config
	configPath string
	remote     string

	itemsRepo     *markdown.Repository
	projectRepo   *markdown.ProjectRepository
	milestoneRepo *markdown.MilestoneRepository
	store         *portfoliosync.Store
	applier       *portfoliosync.Applier

	epics      []*domain.WorkItem
	issues     []*domain.WorkItem
	projects   []*domain.Project
	milestones []*domain.Milestone

	page         Page
	rows         []row
	cursor       int
	expanded     map[string]bool
	width        int
	height       int
	status       string
	err          error
	busy         bool
	detailOffset int

	searching bool
	query     string

	syncChanges []portfoliosync.Change
	resolutions map[string]portfoliosync.ConflictPolicy
}

type row struct {
	ID          string
	Kind        domain.Kind
	Title       string
	Depth       int
	Expandable  bool
	Expanded    bool
	Path        string
	Description string
	State       string
	Project     string
	Milestone   string
	Labels      []string
	RemoteRef   string
	Action      portfoliosync.Action
	Fields      []string
	Synthetic   bool
}

type loadedMsg struct {
	epics      []*domain.WorkItem
	issues     []*domain.WorkItem
	projects   []*domain.Project
	milestones []*domain.Milestone
	err        error
}

type syncPlanMsg struct {
	changes []portfoliosync.Change
	err     error
}

type syncApplyMsg struct {
	result portfoliosync.ApplyResult
	err    error
}

type editorFinishedMsg struct{ err error }

func Run(opts Options) error {
	cfg, err := config.Load(opts.ConfigPath)
	if err != nil {
		return err
	}
	remote, err := selectRemote(cfg, opts.Remote)
	if err != nil && len(cfg.Remotes) > 0 {
		return err
	}

	items := markdown.New(cfg)
	projects := markdown.NewProjectRepository(cfg)
	store := portfoliosync.NewStore(cfg.Storage.Root)
	m := Model{
		cfg:           cfg,
		configPath:    opts.ConfigPath,
		remote:        remote,
		itemsRepo:     items,
		projectRepo:   projects,
		milestoneRepo: markdown.NewMilestoneRepository(cfg),
		store:         store,
		applier:       portfoliosync.NewApplier(cfg, items, projects, store),
		page:          PagePortfolio,
		expanded:      map[string]bool{},
		resolutions:   map[string]portfoliosync.ConflictPolicy{},
		status:        "Loading portfolio…",
	}
	_, err = tea.NewProgram(m).Run()
	return err
}

func (m Model) Init() tea.Cmd { return m.loadCmd() }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case loadedMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			m.status = "Load failed"
			return m, nil
		}
		m.epics, m.issues, m.projects, m.milestones = msg.epics, msg.issues, msg.projects, msg.milestones
		m.status = fmt.Sprintf("Loaded %d epics, %d issues, %d milestones", len(m.epics), len(m.issues), len(m.milestones))
		m.err = nil
		m.rebuildRows()
		return m, nil
	case syncPlanMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			m.status = "Sync plan failed"
			return m, nil
		}
		m.syncChanges = msg.changes
		m.page = PageSync
		m.cursor = 0
		m.status = fmt.Sprintf("Sync plan: %d changes", countNonNoop(msg.changes))
		m.err = nil
		m.rebuildRows()
		return m, nil
	case syncApplyMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			m.status = "Sync apply failed"
			return m, nil
		}
		m.status = fmt.Sprintf("Sync applied: %d created, %d updated, %d pulled, %d closed", msg.result.Created, msg.result.Updated, msg.result.Pulled, msg.result.Closed)
		m.err = nil
		m.resolutions = map[string]portfoliosync.ConflictPolicy{}
		return m, tea.Batch(m.loadCmd(), m.syncPlanCmd())
	case editorFinishedMsg:
		if msg.err != nil {
			m.err = msg.err
			m.status = "Editor failed"
			return m, nil
		}
		m.status = "Reloading after editor"
		return m, m.loadCmd()
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.searching {
		switch key {
		case "esc":
			m.searching = false
			m.query = ""
			m.rebuildRows()
		case "enter":
			m.searching = false
			m.status = fmt.Sprintf("Filter: %s", m.query)
		case "backspace":
			if len(m.query) > 0 {
				_, size := utf8.DecodeLastRuneInString(m.query)
				m.query = m.query[:len(m.query)-size]
				m.rebuildRows()
			}
		default:
			if len(key) == 1 && key >= " " {
				m.query += key
				m.rebuildRows()
			}
		}
		return m, nil
	}

	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "1":
		m.page, m.cursor = PagePortfolio, 0
		m.rebuildRows()
	case "2":
		m.page, m.cursor = PageMilestones, 0
		m.rebuildRows()
	case "3":
		m.page, m.cursor = PageProjects, 0
		m.rebuildRows()
	case "4":
		m.page, m.cursor = PageSync, 0
		m.rebuildRows()
	case "j", "down":
		if m.cursor < len(m.rows)-1 {
			m.cursor++
			m.detailOffset = 0
		}
	case "k", "up":
		if m.cursor > 0 {
			m.cursor--
			m.detailOffset = 0
		}
	case "g", "home":
		m.cursor = 0
	case "G", "shift+g", "end":
		if len(m.rows) > 0 {
			m.cursor = len(m.rows) - 1
		}
	case "h", "left":
		m.setExpanded(false)
	case "l", "right", "enter":
		if m.page == PageSync && key == "l" {
			m.resolveSelected(portfoliosync.ConflictLocal)
		} else {
			m.setExpanded(true)
		}
	case "r":
		if m.page == PageSync {
			m.resolveSelected(portfoliosync.ConflictRemote)
		} else {
			m.status = "Reloading local files"
			return m, m.loadCmd()
		}
	case "R", "shift+r":
		m.status = "Reloading local files"
		return m, m.loadCmd()
	case "/":
		m.searching = true
		m.query = ""
	case "esc":
		if m.query != "" {
			m.query = ""
			m.rebuildRows()
		}
	case "e":
		if r, ok := m.selected(); ok && r.Path != "" {
			return m, editorCmd(r.Path)
		}
	case "s":
		if m.remote == "" {
			m.err = fmt.Errorf("no remote configured")
			return m, nil
		}
		m.busy = true
		m.status = "Building remote sync plan…"
		return m, m.syncPlanCmd()
	case "S", "shift+s":
		if m.remote == "" {
			m.err = fmt.Errorf("no remote configured")
			return m, nil
		}
		m.busy = true
		m.status = "Applying sync…"
		return m, m.syncApplyCmd()
	case "?":
		m.status = "1 portfolio · 2 milestones · 3 projects · 4 sync · j/k move · h/l collapse/expand · ctrl+d/u details · / search · e edit · s plan · S apply · q quit"
	}
	return m, nil
}

func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "Portfolio"
	return v
}

func (m Model) render() string {
	w := m.width
	if w <= 0 {
		w = 100
	}
	h := m.height
	if h <= 0 {
		h = 30
	}
	leftW := max(30, min(48, w/3))
	rightW := max(30, w-leftW-3)
	bodyH := max(8, h-5)

	header := m.renderHeader(w)
	left := panelStyle.Width(leftW).Height(bodyH).Render(m.renderList(leftW-2, bodyH-2))
	right := panelStyle.Width(rightW).Height(bodyH).Render(m.renderDetails(rightW-2, bodyH-2))
	body := lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
	status := m.renderStatus(w)
	return lipgloss.JoinVertical(lipgloss.Left, header, body, status)
}

func (m Model) renderHeader(width int) string {
	tabs := []string{"1 Portfolio", "2 Milestones", "3 Projects", "4 Sync"}
	parts := make([]string, len(tabs))
	for i, tab := range tabs {
		style := tabStyle
		if int(m.page) == i {
			style = activeTabStyle
		}
		parts[i] = style.Render(tab)
	}
	left := strings.Join(parts, " ")
	right := "[/ search] [? help]"
	gap := max(1, width-lipgloss.Width(left)-lipgloss.Width(right))
	return left + strings.Repeat(" ", gap) + mutedStyle.Render(right)
}

func (m Model) renderList(width, height int) string {
	if m.searching {
		return searchStyle.Render("Search: "+m.query+"_") + "\n" + m.renderRows(width, height-1)
	}
	if m.query != "" {
		return mutedStyle.Render("Filter: "+m.query+"  [esc clear]") + "\n" + m.renderRows(width, height-1)
	}
	return m.renderRows(width, height)
}

func (m Model) renderRows(width, height int) string {
	if len(m.rows) == 0 {
		return mutedStyle.Render("No items")
	}
	start := 0
	if m.cursor >= height {
		start = m.cursor - height + 1
	}
	end := min(len(m.rows), start+height)
	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		r := m.rows[i]
		prefix := strings.Repeat("  ", r.Depth)
		if r.Expandable {
			if r.Expanded {
				prefix += "▾ "
			} else {
				prefix += "▸ "
			}
		} else {
			prefix += "  "
		}
		kind := kindBadge(r)
		line := prefix + kind + " " + r.Title
		line = truncate(line, width)
		if i == m.cursor {
			line = selectedStyle.Width(width).Render(line)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderDetails(width, height int) string {
	r, ok := m.selected()
	if !ok {
		return mutedStyle.Render("Select an item")
	}
	var lines []string
	lines = append(lines, titleStyle.Render(r.Title))
	if r.Kind != "" {
		lines = append(lines, fmt.Sprintf("Type: %s", r.Kind))
	}
	if r.State != "" {
		lines = append(lines, fmt.Sprintf("State: %s", r.State))
	}
	if r.ID != "" {
		lines = append(lines, fmt.Sprintf("ID: %s", r.ID))
	}
	if r.Project != "" {
		lines = append(lines, fmt.Sprintf("Project: %s", r.Project))
	}
	if r.Milestone != "" {
		lines = append(lines, fmt.Sprintf("Milestone: %s", r.Milestone))
	}
	if len(r.Labels) > 0 {
		lines = append(lines, fmt.Sprintf("Labels: %s", strings.Join(r.Labels, ", ")))
	}
	if r.RemoteRef != "" {
		lines = append(lines, fmt.Sprintf("GitLab: %s", r.RemoteRef))
	}
	if r.Action != "" {
		lines = append(lines, fmt.Sprintf("Sync: %s", r.Action))
		if len(r.Fields) > 0 {
			lines = append(lines, fmt.Sprintf("Changes: %s", strings.Join(r.Fields, ", ")))
		}
		if r.Action == portfoliosync.ActionConflict {
			choice := "unresolved"
			if p := m.resolutions[r.ID]; p != "" {
				choice = string(p)
			}
			lines = append(lines, "Resolution: "+choice, "", "l = local wins   r = GitLab wins")
		}
	}
	if r.Path != "" {
		lines = append(lines, fmt.Sprintf("File: %s", r.Path))
	}
	if r.Description != "" {
		lines = append(lines, "", headingStyle.Render("Description"), wrapPlain(r.Description, width))
	}
	text := strings.Join(lines, "\n")
	return cropLinesFrom(text, m.detailOffset, height)
}

func (m Model) renderStatus(width int) string {
	status := m.status
	if m.busy {
		status = "◌ " + status
	}
	if m.err != nil {
		status = "ERROR: " + m.err.Error()
		return errorStyle.Width(width).Render(truncate(status, width))
	}
	return statusStyle.Width(width).Render(truncate(status, width))
}

func (m *Model) rebuildRows() {
	var rows []row
	switch m.page {
	case PagePortfolio:
		rows = m.portfolioRows()
	case PageMilestones:
		rows = m.milestoneRows()
	case PageProjects:
		rows = m.projectRows()
	case PageSync:
		rows = m.syncRows()
	}
	if q := strings.ToLower(strings.TrimSpace(m.query)); q != "" {
		filtered := rows[:0]
		for _, r := range rows {
			hay := strings.ToLower(strings.Join([]string{r.Title, r.ID, r.Description, r.Project, r.Milestone, strings.Join(r.Labels, " "), strings.Join(r.Fields, " ")}, " "))
			if strings.Contains(hay, q) {
				filtered = append(filtered, r)
			}
		}
		rows = filtered
	}
	m.rows = rows
	if m.cursor >= len(m.rows) {
		m.cursor = max(0, len(m.rows)-1)
	}
}

func (m Model) portfolioRows() []row {
	tree, err := portfolio.Build(m.epics, m.issues, portfolio.BuildOptions{IncludeClosed: true})
	if err != nil {
		return []row{{Title: "Invalid hierarchy: " + err.Error(), Synthetic: true}}
	}
	var out []row
	seenIssues := map[string]bool{}
	var walk func(*portfolio.EpicNode, int)
	walk = func(n *portfolio.EpicNode, depth int) {
		key := "epic:" + n.Epic.ID
		expanded := m.expandedValue(key, true)
		hasChildren := len(n.Children)+len(n.Issues) > 0
		out = append(out, workItemRow(n.Epic, depth, hasChildren, expanded, m.remote))
		if !expanded {
			return
		}
		for _, child := range n.Children {
			walk(child, depth+1)
		}
		for _, issue := range n.Issues {
			seenIssues[issue.ID] = true
			out = append(out, workItemRow(issue, depth+1, false, false, m.remote))
		}
	}
	for _, root := range tree.Roots {
		walk(root, 0)
	}
	var orphan []*domain.WorkItem
	for _, issue := range m.issues {
		if !seenIssues[issue.ID] {
			orphan = append(orphan, issue)
		}
	}
	if len(orphan) > 0 {
		key := "synthetic:orphan"
		expanded := m.expandedValue(key, true)
		out = append(out, row{ID: key, Title: "Unparented issues", Expandable: true, Expanded: expanded, Synthetic: true})
		if expanded {
			for _, issue := range orphan {
				out = append(out, workItemRow(issue, 1, false, false, m.remote))
			}
		}
	}
	return out
}

func (m Model) milestoneRows() []row {
	var out []row
	for _, milestone := range m.milestones {
		key := "milestone:" + milestone.ID
		var children []*domain.WorkItem
		for _, item := range append(append([]*domain.WorkItem{}, m.epics...), m.issues...) {
			if item.Milestone == milestone.ID || item.Milestone == milestone.Slug || strings.EqualFold(item.Milestone, milestone.Title) {
				children = append(children, item)
			}
		}
		expanded := m.expandedValue(key, true)
		r := milestoneRow(milestone, 0, len(children) > 0, expanded, m.remote)
		out = append(out, r)
		if expanded {
			for _, item := range children {
				out = append(out, workItemRow(item, 1, false, false, m.remote))
			}
		}
	}
	return out
}

func (m Model) projectRows() []row {
	var out []row
	for _, project := range m.projects {
		key := "project:" + project.ID
		var issues []*domain.WorkItem
		for _, issue := range m.issues {
			if issue.Project == project.ID {
				issues = append(issues, issue)
			}
		}
		expanded := m.expandedValue(key, true)
		out = append(out, row{ID: project.ID, Title: project.Name, Kind: "project", Description: project.Description, Path: project.Path, Project: project.GitLab.Path, Expandable: len(issues) > 0, Expanded: expanded})
		if expanded {
			for _, issue := range issues {
				out = append(out, workItemRow(issue, 1, false, false, m.remote))
			}
		}
	}
	return out
}

func (m Model) syncRows() []row {
	if len(m.syncChanges) == 0 {
		return nil
	}
	changes := append([]portfoliosync.Change(nil), m.syncChanges...)
	sort.SliceStable(changes, func(i, j int) bool {
		return syncRank(changes[i].Action) < syncRank(changes[j].Action)
	})
	var out []row
	for _, c := range changes {
		if c.Action == portfoliosync.ActionNoop {
			continue
		}
		r := row{ID: c.ID, Kind: c.Kind, Title: c.Title, Action: c.Action, Fields: c.Fields}
		if item := m.findWorkItem(c.ID); item != nil {
			base := workItemRow(item, 0, false, false, m.remote)
			r.Path, r.Description, r.State, r.Project, r.Milestone, r.Labels, r.RemoteRef = base.Path, base.Description, base.State, base.Project, base.Milestone, base.Labels, base.RemoteRef
		} else if milestone := m.findMilestone(c.ID); milestone != nil {
			base := milestoneRow(milestone, 0, false, false, m.remote)
			r.Path, r.Description, r.State, r.RemoteRef = base.Path, base.Description, base.State, base.RemoteRef
		}
		out = append(out, r)
	}
	return out
}

func (m *Model) setExpanded(value bool) {
	r, ok := m.selected()
	if !ok || !r.Expandable {
		return
	}
	key := expansionKey(r)
	m.expanded[key] = value
	m.rebuildRows()
}

func (m *Model) resolveSelected(policy portfoliosync.ConflictPolicy) {
	r, ok := m.selected()
	if !ok || r.Action != portfoliosync.ActionConflict {
		m.status = "Select a conflict first"
		return
	}
	m.resolutions[r.ID] = policy
	m.status = fmt.Sprintf("Conflict %s: %s wins", r.ID, map[portfoliosync.ConflictPolicy]string{portfoliosync.ConflictLocal: "local", portfoliosync.ConflictRemote: "GitLab"}[policy])
}

func (m Model) selected() (row, bool) {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return row{}, false
	}
	return m.rows[m.cursor], true
}

func (m Model) expandedValue(key string, defaultValue bool) bool {
	v, ok := m.expanded[key]
	if !ok {
		return defaultValue
	}
	return v
}

func (m Model) loadCmd() tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		items := markdown.New(cfg)
		epics, err := items.List(domain.KindEpic)
		if err != nil {
			return loadedMsg{err: err}
		}
		issues, err := items.List(domain.KindIssue)
		if err != nil {
			return loadedMsg{err: err}
		}
		projects, err := markdown.NewProjectRepository(cfg).List()
		if err != nil {
			return loadedMsg{err: err}
		}
		milestones, err := markdown.NewMilestoneRepository(cfg).List()
		return loadedMsg{epics: epics, issues: issues, projects: projects, milestones: milestones, err: err}
	}
}

func (m Model) syncPlanCmd() tea.Cmd {
	cfg, remote, store := m.cfg, m.remote, m.store
	items := append(append([]*domain.WorkItem{}, m.epics...), m.issues...)
	milestones := append([]*domain.Milestone{}, m.milestones...)
	return func() tea.Msg {
		ctx := context.Background()
		plan, err := portfoliosync.RemotePlan(ctx, cfg, remote, items, store, false, io.Discard)
		if err != nil {
			return syncPlanMsg{err: err}
		}
		mchanges, err := portfoliosync.RemoteMilestonePlan(ctx, cfg, remote, milestones, store, false, io.Discard)
		if err != nil {
			return syncPlanMsg{err: err}
		}
		changes := append(mchanges, plan.Changes...)
		return syncPlanMsg{changes: changes}
	}
}

func (m Model) syncApplyCmd() tea.Cmd {
	remote, applier := m.remote, m.applier
	items := append(append([]*domain.WorkItem{}, m.epics...), m.issues...)
	overrides := make(map[string]portfoliosync.ConflictPolicy, len(m.resolutions))
	for id, p := range m.resolutions {
		overrides[id] = p
	}
	return func() tea.Msg {
		result, err := applier.Apply(context.Background(), remote, items, portfoliosync.ApplyOptions{ConflictPolicy: portfoliosync.ConflictFail, ConflictOverrides: overrides})
		return syncApplyMsg{result: result, err: err}
	}
}

func editorCmd(path string) tea.Cmd {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		return func() tea.Msg {
			return editorFinishedMsg{err: fmt.Errorf("no editor configured: set VISUAL or EDITOR")}
		}
	}
	cmd := exec.Command("sh", "-c", editor+` "$1"`, "portfolio-editor", path)
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorFinishedMsg{err: err} })
}

func selectRemote(cfg config.Config, requested string) (string, error) {
	if requested != "" {
		if _, ok := cfg.Remotes[requested]; !ok {
			return "", fmt.Errorf("remote %q is not configured", requested)
		}
		return requested, nil
	}
	if len(cfg.Remotes) == 0 {
		return "", nil
	}
	if len(cfg.Remotes) > 1 {
		return "", fmt.Errorf("multiple remotes configured; select one with --remote")
	}
	for name := range cfg.Remotes {
		return name, nil
	}
	return "", nil
}

func workItemRow(item *domain.WorkItem, depth int, expandable, expanded bool, remote string) row {
	ref := item.Remotes[remote]
	return row{ID: item.ID, Kind: item.Kind, Title: item.Title, Depth: depth, Expandable: expandable, Expanded: expanded, Path: item.Path, Description: item.Description, State: item.State, Project: item.Project, Milestone: item.Milestone, Labels: item.Labels, RemoteRef: ref.Reference}
}

func milestoneRow(item *domain.Milestone, depth int, expandable, expanded bool, remote string) row {
	ref := item.Remotes[remote]
	return row{ID: item.ID, Kind: domain.KindMilestone, Title: item.Title, Depth: depth, Expandable: expandable, Expanded: expanded, Path: item.Path, Description: item.Description, State: item.State, RemoteRef: ref.Reference}
}

func expansionKey(r row) string {
	if r.Synthetic {
		return r.ID
	}
	return string(r.Kind) + ":" + r.ID
}

func (m Model) findWorkItem(id string) *domain.WorkItem {
	for _, item := range append(append([]*domain.WorkItem{}, m.epics...), m.issues...) {
		if item.ID == id {
			return item
		}
	}
	return nil
}

func (m Model) findMilestone(id string) *domain.Milestone {
	for _, item := range m.milestones {
		if item.ID == id {
			return item
		}
	}
	return nil
}

func countNonNoop(changes []portfoliosync.Change) int {
	n := 0
	for _, c := range changes {
		if c.Action != portfoliosync.ActionNoop {
			n++
		}
	}
	return n
}

func syncRank(a portfoliosync.Action) int {
	switch a {
	case portfoliosync.ActionConflict:
		return 0
	case portfoliosync.ActionPull:
		return 1
	case portfoliosync.ActionCreate:
		return 2
	case portfoliosync.ActionUpdate, portfoliosync.ActionClose:
		return 3
	default:
		return 4
	}
}

func kindBadge(r row) string {
	if r.Action != "" {
		switch r.Action {
		case portfoliosync.ActionConflict:
			return conflictStyle.Render("!")
		case portfoliosync.ActionPull:
			return pullStyle.Render("↓")
		case portfoliosync.ActionCreate, portfoliosync.ActionUpdate, portfoliosync.ActionClose:
			return pushStyle.Render("↑")
		}
	}
	switch r.Kind {
	case domain.KindEpic:
		return epicStyle.Render("E")
	case domain.KindIssue:
		return issueStyle.Render("I")
	case domain.KindMilestone:
		return milestoneStyle.Render("M")
	case "project":
		return projectStyle.Render("P")
	default:
		return mutedStyle.Render("·")
	}
}

func wrapPlain(s string, width int) string {
	if width < 10 {
		return s
	}
	var out []string
	for _, paragraph := range strings.Split(s, "\n") {
		if len(paragraph) <= width {
			out = append(out, paragraph)
			continue
		}
		words := strings.Fields(paragraph)
		line := ""
		for _, word := range words {
			if line == "" {
				line = word
			} else if lipgloss.Width(line)+1+lipgloss.Width(word) <= width {
				line += " " + word
			} else {
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func cropLinesFrom(s string, offset, height int) string {
	lines := strings.Split(s, "\n")
	if offset >= len(lines) {
		offset = max(0, len(lines)-1)
	}
	end := min(len(lines), offset+height)
	visible := append([]string(nil), lines[offset:end]...)
	if end < len(lines) && len(visible) > 0 {
		visible[len(visible)-1] = "…"
	}
	return strings.Join(visible, "\n")
}

func truncate(s string, width int) string {
	if width <= 0 || lipgloss.Width(s) <= width {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && lipgloss.Width(string(runes))+1 > width {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

var (
	panelStyle     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	tabStyle       = lipgloss.NewStyle().Padding(0, 1)
	activeTabStyle = lipgloss.NewStyle().Bold(true).Underline(true).Padding(0, 1)
	selectedStyle  = lipgloss.NewStyle().Reverse(true)
	mutedStyle     = lipgloss.NewStyle().Faint(true)
	titleStyle     = lipgloss.NewStyle().Bold(true)
	headingStyle   = lipgloss.NewStyle().Bold(true).Underline(true)
	searchStyle    = lipgloss.NewStyle().Bold(true)
	statusStyle    = lipgloss.NewStyle().Faint(true)
	errorStyle     = lipgloss.NewStyle().Bold(true)
	epicStyle      = lipgloss.NewStyle().Bold(true)
	issueStyle     = lipgloss.NewStyle()
	milestoneStyle = lipgloss.NewStyle().Underline(true)
	projectStyle   = lipgloss.NewStyle().Italic(true)
	conflictStyle  = lipgloss.NewStyle().Bold(true)
	pullStyle      = lipgloss.NewStyle().Bold(true)
	pushStyle      = lipgloss.NewStyle().Bold(true)
)

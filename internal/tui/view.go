package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"charm.land/lipgloss/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/tuikit/textutil"
)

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
	bodyH := max(8, h-6)
	header := m.renderHeader(w)

	var body string
	if m.filterPanel != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderFilterPanel(max(18, w-6), bodyH-2))
	} else if m.syncConfirm != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderSyncConfirmation(max(18, w-6), bodyH-2))
	} else if m.page == PageBoard && !m.detailView && m.milestoneImport == nil && m.workItemImport == nil && m.projectImport == nil && m.createForm == nil && m.justCreated == nil {
		body = m.renderBoard(w, bodyH)
	} else if m.projectImport != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderProjectImport(max(18, w-6), bodyH-2))
	} else if m.workItemImport != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderWorkItemImport(max(18, w-6), bodyH-2))
	} else if m.milestoneImport != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderMilestoneImport(max(18, w-6), bodyH-2))
	} else if m.createForm != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderCreateForm(max(18, w-6), bodyH-2))
	} else if m.justCreated != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderCreatedPrompt(max(18, w-6), bodyH-2))
	} else if m.page == PageSync && m.diffView {
		if r, ok := m.selected(); ok {
			body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderDiffView(r, max(18, w-6), bodyH-2))
		} else {
			body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.styles.Muted.Render("Select a sync item"))
		}
	} else if m.detailView {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderDetails(max(18, w-6), bodyH-2))
	} else {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderList(max(18, w-6), bodyH-2))
	}
	if m.syncRun != nil && !m.syncRun.Hidden {
		body = overlay(body, m.renderSyncRun(w, bodyH, time.Now()), w, bodyH)
	}
	if m.deleteDialog != nil {
		body = overlay(body, m.renderDeleteDialog(w, bodyH), w, bodyH)
	}
	if m.releaseNotes != nil {
		body = overlay(body, m.renderReleaseNotesDialog(w, bodyH), w, bodyH)
	}
	if m.shortcutHelp != nil {
		// The shortcut dialog floats over the current screen.
		body = overlay(body, m.renderShortcutHelp(w, bodyH), w, bodyH)
	}
	statusBar := m.renderStatusBar(w)
	footer := m.renderFooter(w)
	return lipgloss.JoinVertical(lipgloss.Left, header, body, statusBar, footer)
}

func (m Model) renderHeader(width int) string {
	brand := m.styles.HeaderBrand.Render("Portfolio")
	remote := m.remote
	if remote == "" {
		remote = "local"
	}
	metricText := fmt.Sprintf("%s  │  %d epics  │  %d issues  │  %d milestones", remote, len(m.epics), len(m.issues), len(m.milestones))
	if width < 80 {
		metricText = fmt.Sprintf("%dE %dI %dM", len(m.epics), len(m.issues), len(m.milestones))
	}
	metrics := m.styles.HeaderMetric.Render(metricText)
	state := m.styles.Status.Render("● local")
	if len(m.syncChanges) > 0 {
		if countNonNoop(m.syncChanges) == 0 {
			state = m.styles.Open.Render("● synced")
		} else {
			state = m.styles.Push.Render(fmt.Sprintf("● %d pending", countNonNoop(m.syncChanges)))
		}
	}
	top := brand + "  " + metrics
	gap := max(1, width-lipgloss.Width(top)-lipgloss.Width(state))
	top += strings.Repeat(" ", gap) + state

	tabs := []string{"1 Portfolio", "2 Epics", "3 Issues", "4 Milestones", "5 Projects", "6 Sync", "7 Board"}
	if width < 100 {
		tabs = []string{"1 Port", "2 Epics", "3 Issues", "4 Miles", "5 Proj", "6 Sync", "7 Board"}
	}
	parts := make([]string, len(tabs))
	for i, tab := range tabs {
		style := m.styles.Tab
		if int(m.page) == i {
			style = m.styles.ActiveTab
		}
		parts[i] = style.Render(tab)
	}
	return lipgloss.JoinVertical(
		lipgloss.Left,
		textutil.TruncateANSI(top, width),
		textutil.TruncateANSI(strings.Join(parts, " "), width),
	)
}

func (m Model) renderStatusBar(width int) string {
	message := strings.TrimSpace(m.status)
	prefix := "ℹ "
	style := m.styles.Status

	if m.err != nil {
		message = m.err.Error()
		if m.logger != nil && m.logger.Path() != "" {
			message += "  [log: " + m.logger.Path() + "]"
		}
		prefix = "✕ "
		style = m.styles.Error
	} else if m.busy && m.syncRun != nil && !m.syncRun.done() {
		message = m.syncRunStatus()
		prefix = ""
	} else if m.busy && m.syncProgress != nil {
		message = syncProgressStatus(*m.syncProgress)
		prefix = ""
	} else if m.busy {
		prefix = "◌ "
	}

	if message == "" {
		message = "Ready"
		prefix = "✓ "
	}

	contentWidth := max(1, width-2)
	text := textutil.TruncateANSI(prefix+message, contentWidth)
	pad := max(0, contentWidth-lipgloss.Width(text))

	// The status occupies its own full-width row and is intentionally separate
	// from keyboard hints. This makes transient information and errors visible
	// without visually merging them into the command menu.
	return style.Inline(true).Render(" " + text + strings.Repeat(" ", pad) + " ")
}

func (m Model) renderFooter(width int) string {
	var pairs [][2]string
	if m.syncConfirm != nil {
		pairs = [][2]string{{"enter", "confirm"}, {"esc", "cancel"}}
	} else if m.deleteDialog != nil {
		pairs = [][2]string{{"d", "delete"}, {"esc", "cancel"}}
		if m.deleteDialog.Missing {
			pairs = [][2]string{{"d", "delete"}, {"u", "unlink"}, {"o", "open web"}, {"esc", "cancel"}}
		}
	} else if m.releaseNotes != nil && m.releaseNotes.Viewing != "" {
		pairs = [][2]string{{"j/k", "scroll"}, {"tab", "switch"}, {"e", "edit"}, {"esc", "back"}}
	} else if m.releaseNotes != nil {
		pairs = [][2]string{{"g/G", "generate"}, {"i/c", "view"}, {"e", "edit"}, {"p", "publish"}, {"esc", "close"}}
	} else if m.projectImport != nil {
		pairs = [][2]string{{"j/k", "navigate"}, {"/", "search"}, {"enter", "import/refresh"}, {"r", "reload list"}, {"esc", "cancel"}}
	} else if m.workItemImport != nil {
		if m.workItemImport.Kind == domain.KindEpic {
			pairs = [][2]string{{"j/k", "navigate"}, {"/", "search"}, {"enter", "import/refresh"}, {"c", "children"}, {"esc", "cancel"}}
		} else {
			pairs = [][2]string{
				{"j/k", "navigate"},
				{"space", "select"},
				{"a", "all visible"},
				{"/", "search"},
				{"enter", "import selected"},
				{"esc", "cancel"},
			}
		}
	} else if m.createForm != nil {
		action := "create"
		if m.createForm.Import {
			action = "import"
		} else if m.createForm.Editing {
			action = "save"
		}
		if m.createForm.Picker != nil {
			pairs = [][2]string{{"type", "filter"}, {"↑/↓", "navigate"}, {"enter", "select"}, {"esc", "cancel picker"}}
		} else {
			pairs = [][2]string{{"tab", "field"}, {"shift+tab", "previous"}, {"enter", "choose/next"}, {"ctrl+s", action}, {"ctrl+g", "writing assistant"}, {"E", "external description"}, {"esc", "cancel"}}
		}
	} else if m.justCreated != nil {
		pairs = [][2]string{{"e", "edit description"}, {"enter", "select"}, {"esc", "close"}}
	} else if m.detailView {
		pairs = [][2]string{{"esc", "list"}, {"e", "edit fields"}, {"E", "description"}, {"ctrl+d/u", "scroll"}, {"o", "open web"}}
		if m.page == PageMilestones || m.page == PageProjects {
			pairs = append(pairs, [2]string{"N", "new issue"})
		}
	} else if m.page == PageSync && m.diffView {
		pairs = [][2]string{{"esc", "back"}, {"l", "local"}, {"r", "GitLab"}, {"space", "select"}, {"a", "apply selection"}, {"ctrl+d/u", "scroll"}}
	} else if m.page == PageSync {
		pairs = [][2]string{{"j/k", "navigate"}, {"space", "select"}, {"a", "apply selection"}, {"S", "apply ready"}, {"enter/d", "diff"}, {"l/r", "force source"}, {"D", "detach blocked"}, {"X", "missing item"}, {"A", "visible"}, {"x", "clear"}, {"o", "open web"}}
	} else if m.page == PageBoard {
		pairs = [][2]string{{"h/l", "column"}, {"j/k", "item"}, {"H/L", "move"}, {"enter", "details"}, {"tab", "issues/epics"}, {"n", "new"}, {"e", "edit"}, {"/", "search"}, {"f", "filters"}, {"o", "open web"}}
	} else if m.page == PageProjects || m.page == PageMilestones {
		pairs = [][2]string{{"j/k", "navigate"}, {"enter", "details"}, {"n", "new"}, {"N", "new issue"}, {"i", "browse import"}, {"u", "refresh issues"}, {"e", "edit"}, {"/", "search"}, {"f", "filters"}, {"s", "plan"}, {"h/l", "fold"}, {"o", "open web"}}
	} else if m.page == PageEpics {
		pairs = [][2]string{{"j/k", "navigate"}, {"enter", "details"}, {"n", "new"}, {"i", "browse import"}, {"v", "issues"}, {"e", "edit"}, {"E", "description"}, {"/", "search"}, {"f", "filters"}, {"u", "refresh descendants"}, {"s", "plan"}, {"h/l", "fold"}, {"o", "open web"}}
	} else {
		pairs = [][2]string{{"j/k", "navigate"}, {"enter", "details"}, {"n", "new"}, {"i", "browse import"}, {"e", "edit"}, {"E", "description"}, {"/", "search"}, {"f", "filters"}, {"s", "plan"}, {"I", "direct import"}, {"h/l", "fold"}, {"o", "open web"}}
	}

	if m.syncRun != nil && m.syncRun.Hidden && !m.syncRun.done() {
		pairs = append([][2]string{{"p", "show progress"}}, pairs...)
	}
	hints := make([]keyHint, 0, len(pairs))
	for _, p := range pairs {
		hints = append(hints, keyHint{Key: p[0], Desc: p[1]})
	}
	// "?" is taken as text in forms, pickers and import searches; F1 works
	// everywhere.
	pinned := helpHint
	if m.createForm != nil || m.filterPanel != nil || m.projectImport != nil || m.workItemImport != nil || m.milestoneImport != nil {
		pinned = keyHint{Key: "f1", Desc: "help"}
	}
	return " " + m.renderKeyHints(hints, &pinned, max(0, width-2))
}

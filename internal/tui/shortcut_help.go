package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type shortcutHelp struct {
	Query  string
	All    bool
	Offset int
}

type shortcutEntry struct {
	Keys, Action, Description, Group string
	Pages                            []Page
	Context                          string
}

func (m Model) helpContext() string {
	switch {
	case m.createForm != nil && m.createForm.Assistant != nil:
		return "assistant"
	case m.createForm != nil && m.createForm.Picker != nil:
		return "picker"
	case m.createForm != nil:
		return "form"
	case m.filterPanel != nil:
		return "filters"
	case m.syncConfirm != nil:
		return "confirmation"
	case m.projectImport != nil || m.workItemImport != nil || m.milestoneImport != nil:
		return "import"
	case m.detailView:
		return "details"
	default:
		return "list"
	}
}

func shortcuts() []shortcutEntry {
	var out []shortcutEntry
	add := func(keys, action, description, group, context string, pages ...Page) {
		out = append(out, shortcutEntry{keys, action, description, group, pages, context})
	}
	add("f1 / ?", "help", "Show contextual shortcuts; F1 works in text fields", "General", "")
	add("1–7", "switch panel", "Portfolio, epics, issues, milestones, projects, sync, board", "Navigation", "list")
	add("j/k / ↑↓", "move", "Select previous or next row", "Navigation", "list")
	add("h/l / ←→", "expand / collapse", "Navigate tree or board columns", "Navigation", "list")
	add("g / G", "first / last", "Jump to beginning or end of list", "Navigation", "list")
	add("enter", "details", "Open selected item or sync diff", "Navigation", "list")
	add("/", "search", "Filter visible rows by text", "Filtering", "list")
	add("f / F", "filters", "Edit filters / clear filters", "Filtering", "list")
	add("n", "new", "Create item in current panel", "Actions", "list")
	add("N", "new issue", "Create an issue in the selected milestone or project", "Actions", "list", PageMilestones, PageProjects)
	add("e / E", "edit", "Edit item / open external editor", "Actions", "list")
	add("ctrl+y", "synthesize epic", "Generate missing epic description from linked issues", "Actions", "list", PageEpics, PagePortfolio, PageBoard)
	add("o", "open browser", "Open selected item in GitLab", "Actions", "list")
	add("r / R", "refresh", "Reload data / full sync verification on Sync", "Actions", "list")
	add("i / I", "import", "Browse remote items / import by identifier", "Actions", "list", PageIssues, PageEpics, PageMilestones, PageProjects)
	add("u", "refresh collection", "Refresh project, milestone or epic from GitLab", "Actions", "list", PageProjects, PageMilestones, PageEpics)
	add("space / A / x", "selection", "Toggle, select all, or clear sync selection", "Sync", "list", PageSync)
	add("l / r", "force source", "Prefer local or remote on selected sync changes", "Sync", "list", PageSync)
	add("a", "apply", "Apply selected sync changes", "Sync", "list", PageSync)
	add("p", "show progress", "Show the progress of a sync running in the background", "Sync", "list", PageSync)
	add("d / D", "diff / detach", "View diff or detach blocked dependency", "Sync", "list", PageSync)
	add("X", "missing item", "Delete or unlink an item that GitLab no longer returns", "Sync", "list", PageSync)
	add("D", "delete", "Move the selected issue or epic to the trash (GitLab is unchanged)", "Actions", "list", PageIssues, PageEpics, PagePortfolio)
	add("tab", "board kind", "Toggle issue/epic board", "Board", "list", PageBoard)
	add("H / L / m", "move status", "Move selected board item between statuses", "Board", "list", PageBoard)
	add("esc", "back", "Close current dialog or detail", "General", "")
	add("q / ctrl+c", "quit", "Exit the TUI outside dialogs", "General", "list")
	add("tab / shift+tab", "next / previous", "Move between form fields", "Form", "form")
	add("enter", "choose / next", "Accept selection or move to next field", "Form", "form")
	add("ctrl+s", "save", "Submit form", "Form", "form")
	add("ctrl+g", "LLM assistant", "Open writing assistant for issue or epic", "Form", "form")
	add("ctrl+y", "synthesize epic", "Enrich empty epic description from linked issues", "Form", "form")
	add("↑↓ / enter", "choose", "Navigate and accept matching options", "Picker", "picker")
	add("Type", "search", "Filter picker options", "Picker", "picker")
	add("←→", "mode", "Choose writing mode", "Assistant", "assistant")
	add("ctrl+p", "project", "Cycle authoring context project", "Assistant", "assistant")
	add("ctrl+t", "context", "Enable or disable AGENTS.md context", "Assistant", "assistant")
	add("ctrl+v", "preview", "Inspect AGENTS.md context", "Assistant", "assistant")
	add("enter", "generate / apply", "Generate draft or apply complete proposal", "Assistant", "assistant")
	add("1 / 2 / 3", "apply field", "Apply title, description or labels in proposal", "Assistant", "assistant")
	add("f1", "help", "Show shortcuts without modifying the prompt", "Assistant", "assistant")
	add("esc", "cancel / back", "Return to form or close context preview", "Assistant", "assistant")
	add("↑↓", "navigate", "Move selection in import browser", "Import", "import")
	add("enter", "select", "Open or import selected entry", "Import", "import")
	add("esc", "back", "Close import browser", "Import", "import")
	add("enter / esc", "confirm / cancel", "Resolve confirmation dialog", "Dialog", "confirmation")
	add("↑↓ / enter", "filter options", "Navigate and select filter values", "Filtering", "filters")
	add("esc", "back", "Close filter editor", "Filtering", "filters")
	add("ctrl+d / ctrl+u", "scroll", "Scroll item details", "Details", "details")
	add("e / E", "edit", "Edit selected item", "Details", "details")
	add("ctrl+y", "synthesize epic", "Enrich selected epic from linked issues", "Details", "details")
	add("o", "open browser", "Open selected item in GitLab", "Details", "details")
	return out
}

func (m Model) filteredShortcuts() []shortcutEntry {
	if m.shortcutHelp == nil {
		return nil
	}
	ctx := m.helpContext()
	query := strings.ToLower(strings.TrimSpace(m.shortcutHelp.Query))
	out := make([]shortcutEntry, 0)
	for _, s := range shortcuts() {
		if !m.shortcutHelp.All && s.Context != "" && s.Context != ctx {
			continue
		}
		if !m.shortcutHelp.All && len(s.Pages) > 0 {
			found := false
			for _, p := range s.Pages {
				if p == m.page {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if query != "" && !strings.Contains(strings.ToLower(s.Keys+" "+s.Action+" "+s.Description+" "+s.Group), query) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func (m Model) handleShortcutHelpKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	h := m.shortcutHelp
	if h == nil {
		return m, nil
	}
	switch msg.String() {
	case "esc", "f1":
		m.shortcutHelp = nil
	case "tab":
		h.All = !h.All
		h.Offset = 0
	case "up", "ctrl+p":
		h.Offset = max(0, h.Offset-1)
	case "down", "ctrl+n":
		h.Offset++
	case "pgdown":
		h.Offset += max(1, m.height/2)
	case "pgup":
		h.Offset = max(0, h.Offset-max(1, m.height/2))
	case "backspace":
		if len(h.Query) > 0 {
			_, size := utf8.DecodeLastRuneInString(h.Query)
			h.Query = h.Query[:len(h.Query)-size]
			h.Offset = 0
		}
	default:
		if len(msg.String()) == 1 && msg.String() >= " " {
			h.Query += msg.String()
			h.Offset = 0
		}
	}
	return m, nil
}

// renderShortcutHelp renders the shortcut dialog, after Crush's dialogs: a
// rounded accent frame, a title with a ╱╱╱ gradient rule, a filter prompt,
// shortcuts laid out in grouped columns and a key hint line at the bottom.
func (m Model) renderShortcutHelp(screenWidth, screenHeight int) string {
	h := m.shortcutHelp
	if h == nil {
		return ""
	}
	frame := m.styles.Dialog
	dialogWidth := min(max(40, screenWidth-4), 104)
	dialogWidth = min(dialogWidth, screenWidth)
	inner := max(10, dialogWidth-frame.GetHorizontalFrameSize())

	// Title with the current/all toggle on the right.
	here, all := m.styles.DialogPillOn, m.styles.DialogPill
	if h.All {
		here, all = all, here
	}
	toggle := here.Render("this screen") + all.Render("all")
	title := m.dialogTitle("Shortcuts", inner-lipgloss.Width(toggle)-1) + " " + toggle

	prompt := m.styles.DialogPrompt.Render("> ")
	if h.Query == "" {
		prompt += m.styles.Muted.Render("type to filter")
	} else {
		prompt += h.Query + m.styles.DialogPrompt.Render("▏")
	}

	entries := m.filteredShortcuts()
	body := m.shortcutColumns(entries, inner)
	// Esc is pinned: the way out must always be visible.
	closeHint := keyHint{Key: "esc", Desc: "close"}
	footer := m.renderKeyHints([]keyHint{
		{Key: "tab", Desc: "this screen / all"},
		{Key: "↑↓", Desc: "scroll"},
		{Key: fmt.Sprint(len(entries)), Desc: plural(len(entries), "shortcut")},
	}, &closeHint, inner)

	// Fixed parts: title, blank, prompt, blank, (body), blank, footer.
	// Leave a line above and below so the dialog visibly floats.
	maxBody := max(1, screenHeight-2-frame.GetVerticalFrameSize()-6)
	if h.Offset > max(0, len(body)-maxBody) {
		h.Offset = max(0, len(body)-maxBody)
	}
	visible := body[h.Offset:min(len(body), h.Offset+maxBody)]
	if len(body) > maxBody {
		footer = m.renderKeyHints([]keyHint{
			{Key: "tab", Desc: "this screen / all"},
			{Key: "↑↓", Desc: fmt.Sprintf("scroll %d/%d", h.Offset+len(visible), len(body))},
			{Key: fmt.Sprint(len(entries)), Desc: plural(len(entries), "shortcut")},
		}, &closeHint, inner)
	}

	lines := []string{title, "", prompt, ""}
	lines = append(lines, visible...)
	lines = append(lines, "", footer)
	for i, line := range lines {
		lines[i] = truncateANSI(line, inner)
	}
	return frame.Width(dialogWidth).Render(strings.Join(lines, "\n"))
}

// shortcutColumns lays shortcut groups out in as many columns as the width
// allows, each group a heading followed by aligned "key  action" rows, like a
// full help view. Narrow screens and searches get one column with the
// descriptions.
func (m Model) shortcutColumns(entries []shortcutEntry, width int) []string {
	if len(entries) == 0 {
		return []string{m.styles.Muted.Render("No matching shortcuts")}
	}
	type group struct {
		name    string
		entries []shortcutEntry
	}
	var groups []*group
	index := map[string]*group{}
	for _, e := range entries {
		name := e.Group
		if m.shortcutHelp.All {
			name = shortcutGroupLabel(e.Group, e.Context)
		}
		g, ok := index[name]
		if !ok {
			g = &group{name: name}
			index[name] = g
			groups = append(groups, g)
		}
		g.entries = append(g.entries, e)
	}

	keyWidth, actionWidth := 0, 0
	for _, e := range entries {
		keyWidth = max(keyWidth, lipgloss.Width(e.Keys))
		actionWidth = max(actionWidth, lipgloss.Width(e.Action))
	}
	keyWidth = min(keyWidth, 18)
	const gap = 4
	columnWidth := keyWidth + 2 + actionWidth
	columns := max(1, min(3, (width+gap)/(columnWidth+gap)))
	// A search narrows the list: show it as one column with descriptions.
	if strings.TrimSpace(m.shortcutHelp.Query) != "" {
		columns = 1
	}
	withDescription := columns == 1

	block := func(g *group) []string {
		lines := []string{m.styles.Heading.Render(g.name)}
		for _, e := range g.entries {
			key := m.styles.HelpKey.Render(padRight(truncate(e.Keys, keyWidth), keyWidth))
			line := key + "  " + m.styles.HelpAction.Render(e.Action)
			if withDescription {
				line = key + "  " + m.styles.HelpAction.Render(padRight(e.Action, actionWidth)) + "  " + m.styles.HelpDesc.Render(e.Description)
			}
			lines = append(lines, line)
		}
		return lines
	}
	if columns == 1 {
		var out []string
		for i, g := range groups {
			if i > 0 {
				out = append(out, "")
			}
			out = append(out, block(g)...)
		}
		return out
	}

	// Place each group in the currently shortest column, which keeps the
	// columns balanced while preserving the group order down each column.
	cols := make([][]string, columns)
	for _, g := range groups {
		shortest := 0
		for i := range cols {
			if len(cols[i]) < len(cols[shortest]) {
				shortest = i
			}
		}
		if len(cols[shortest]) > 0 {
			cols[shortest] = append(cols[shortest], "")
		}
		cols[shortest] = append(cols[shortest], block(g)...)
	}
	rendered := make([]string, 0, columns*2)
	for i, col := range cols {
		if i > 0 {
			rendered = append(rendered, strings.Repeat(" ", gap))
		}
		rendered = append(rendered, lipgloss.NewStyle().Width(columnWidth).Render(strings.Join(col, "\n")))
	}
	return strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, rendered...), "\n")
}

func padRight(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-lipgloss.Width(s)))
}

// contextLabels names the help contexts in the "all" view. The main screen
// ("list") needs no label: its groups read naturally on their own.
var contextLabels = map[string]string{
	"details":      "details",
	"form":         "forms",
	"picker":       "pickers",
	"assistant":    "writing assistant",
	"import":       "import",
	"confirmation": "dialogs",
	"filters":      "filters",
}

// shortcutGroupLabel adds the context to a group name in the "all" view,
// unless the group already names it (Form, Picker, Import…).
func shortcutGroupLabel(group, context string) string {
	label, ok := contextLabels[context]
	if !ok || strings.HasPrefix(strings.ToLower(label), strings.ToLower(group)) ||
		strings.HasPrefix(strings.ToLower(group), strings.ToLower(context)) {
		return group
	}
	return group + " · " + label
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

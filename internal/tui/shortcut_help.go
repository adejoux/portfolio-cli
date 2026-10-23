package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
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
	add("F1 / ?", "Help", "Show contextual shortcuts; F1 works in text fields", "General", "")
	add("1–7", "Switch panel", "Portfolio, epics, issues, milestones, projects, sync, board", "Navigation", "list")
	add("j/k / ↑↓", "Move", "Select previous or next row", "Navigation", "list")
	add("h/l / ←→", "Expand / collapse", "Navigate tree or board columns", "Navigation", "list")
	add("g / G", "First / last", "Jump to beginning or end of list", "Navigation", "list")
	add("Enter", "Details", "Open selected item or sync diff", "Navigation", "list")
	add("/", "Search", "Filter visible rows by text", "Filtering", "list")
	add("f / F", "Filters", "Edit filters / clear filters", "Filtering", "list")
	add("n", "New", "Create item in current panel", "Actions", "list")
	add("e / E", "Edit", "Edit item / open external editor", "Actions", "list")
	add("Ctrl+Y", "Synthesize epic", "Generate missing epic description from linked issues", "Actions", "list", PageEpics, PagePortfolio, PageBoard)
	add("o", "Open browser", "Open selected item in GitLab", "Actions", "list")
	add("r / R", "Refresh", "Reload data / full sync verification on Sync", "Actions", "list")
	add("i / I", "Import", "Browse remote items / import by identifier", "Actions", "list", PageIssues, PageEpics, PageMilestones, PageProjects)
	add("u", "Refresh collection", "Refresh project, milestone or epic from GitLab", "Actions", "list", PageProjects, PageMilestones, PageEpics)
	add("Space / A / x", "Selection", "Toggle, select all, or clear sync selection", "Sync", "list", PageSync)
	add("l / r", "Force source", "Prefer local or remote on selected sync changes", "Sync", "list", PageSync)
	add("a", "Apply", "Apply selected sync changes", "Sync", "list", PageSync)
	add("d / D", "Diff / detach", "View diff or detach blocked dependency", "Sync", "list", PageSync)
	add("Tab", "Board kind", "Toggle issue/epic board", "Board", "list", PageBoard)
	add("H / L / m", "Move status", "Move selected board item between statuses", "Board", "list", PageBoard)
	add("Esc", "Back", "Close current dialog or detail", "General", "")
	add("q / Ctrl+C", "Quit", "Exit the TUI outside dialogs", "General", "list")
	add("Tab / Shift+Tab", "Next / previous", "Move between form fields", "Form", "form")
	add("Enter", "Choose / next", "Accept selection or move to next field", "Form", "form")
	add("Ctrl+S", "Save", "Submit form", "Form", "form")
	add("Ctrl+G", "LLM assistant", "Open writing assistant for issue or epic", "Form", "form")
	add("Ctrl+Y", "Synthesize epic", "Enrich empty epic description from linked issues", "Form", "form")
	add("↑↓ / Enter", "Choose", "Navigate and accept matching options", "Picker", "picker")
	add("Type", "Search", "Filter picker options", "Picker", "picker")
	add("←→", "Mode", "Choose writing mode", "Assistant", "assistant")
	add("Ctrl+P", "Project", "Cycle authoring context project", "Assistant", "assistant")
	add("Ctrl+T", "Context", "Enable or disable AGENTS.md context", "Assistant", "assistant")
	add("Ctrl+V", "Preview", "Inspect AGENTS.md context", "Assistant", "assistant")
	add("Enter", "Generate / apply", "Generate draft or apply complete proposal", "Assistant", "assistant")
	add("1 / 2 / 3", "Apply field", "Apply title, description or labels in proposal", "Assistant", "assistant")
	add("F1", "Help", "Show shortcuts without modifying the prompt", "Assistant", "assistant")
	add("Esc", "Cancel / back", "Return to form or close context preview", "Assistant", "assistant")
	add("↑↓", "Navigate", "Move selection in import browser", "Import", "import")
	add("Enter", "Select", "Open or import selected entry", "Import", "import")
	add("Esc", "Back", "Close import browser", "Import", "import")
	add("Enter / Esc", "Confirm / cancel", "Resolve confirmation dialog", "Dialog", "confirmation")
	add("↑↓ / Enter", "Filter options", "Navigate and select filter values", "Filtering", "filters")
	add("Esc", "Back", "Close filter editor", "Filtering", "filters")
	add("Ctrl+D / Ctrl+U", "Scroll", "Scroll item details", "Details", "details")
	add("e / E", "Edit", "Edit selected item", "Details", "details")
	add("Ctrl+Y", "Synthesize epic", "Enrich selected epic from linked issues", "Details", "details")
	add("o", "Open browser", "Open selected item in GitLab", "Details", "details")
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

func (m Model) renderShortcutHelp(width, height int) string {
	h := m.shortcutHelp
	if h == nil {
		return ""
	}
	width = max(24, width)
	entries := m.filteredShortcuts()
	title := "Keyboard shortcuts · current context"
	if h.All {
		title = "Keyboard shortcuts · all contexts"
	}
	lines := []string{m.styles.Title.Render(title), m.styles.Muted.Render("Type to search · Tab: current/all · F1/Esc: close"), "Search: " + h.Query + "_", ""}
	maxRows := max(1, height-6)
	if h.Offset > max(0, len(entries)-maxRows) {
		h.Offset = max(0, len(entries)-maxRows)
	}
	end := min(len(entries), h.Offset+maxRows)
	lastGroup := ""
	for _, e := range entries[h.Offset:end] {
		group := e.Group
		if h.All && e.Context != "" {
			group += " · " + e.Context
		}
		if group != lastGroup {
			lines = append(lines, m.styles.Heading.Render(group))
			lastGroup = group
		}
		line := fmt.Sprintf("%-18s %-23s %s", e.Keys, e.Action, e.Description)
		lines = append(lines, truncateANSI(line, width-2))
	}
	if len(entries) == 0 {
		lines = append(lines, m.styles.Muted.Render("No matching shortcuts"))
	}
	lines = append(lines, m.styles.Muted.Render(fmt.Sprintf("%d shortcuts · ↑↓ scroll", len(entries))))
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
}

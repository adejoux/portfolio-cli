package tui

import (
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/tuikit/help"
)

// newShortcutHelp opens the shortcut dialog over every portfolio shortcut.
func newShortcutHelp() *help.Dialog {
	return help.New(shortcuts(), contextLabels)
}

// pageScope is the help scope of a page.
func pageScope(p Page) string {
	return strconv.Itoa(int(p))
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

func shortcuts() []help.Entry {
	var out []help.Entry
	add := func(keys, action, description, group, context string, pages ...Page) {
		var scopes []string
		for _, p := range pages {
			scopes = append(scopes, pageScope(p))
		}
		out = append(out, help.Entry{Keys: keys, Action: action, Description: description, Group: group, Context: context, Scopes: scopes})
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
	add("r / R", "refresh", "Reload data / full sync verification on Sync (R on Milestones: release notes)", "Actions", "list")
	add("i / I", "import", "Browse remote items / import by identifier", "Actions", "list", PageIssues, PageEpics, PageMilestones, PageProjects)
	add("u", "refresh collection", "Refresh project, milestone or epic from GitLab", "Actions", "list", PageProjects, PageMilestones, PageEpics)
	add("space / A / x", "selection", "Toggle, select all, or clear sync selection", "Sync", "list", PageSync)
	add("l / r", "force source", "Prefer local or remote on selected sync changes", "Sync", "list", PageSync)
	add("a", "apply", "Apply selected sync changes", "Sync", "list", PageSync)
	add("p", "show progress", "Show the progress of a sync running in the background", "Sync", "list", PageSync)
	add("d / D", "diff / detach", "View diff or detach blocked dependency", "Sync", "list", PageSync)
	add("X", "missing item", "Delete or unlink an item that GitLab no longer returns", "Sync", "list", PageSync)
	add("D", "delete", "Move the selected issue, epic or milestone to the trash (GitLab is unchanged)", "Actions", "list", PageIssues, PageEpics, PagePortfolio, PageMilestones)
	add("R", "release notes", "Write or publish the release notes of the selected milestone", "Actions", "list", PageMilestones)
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

func (m Model) handleShortcutHelpKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.shortcutHelp.Update(msg, m.height) {
		m.shortcutHelp = nil
	}
	return m, nil
}

// renderShortcutHelp renders the shortcut dialog for the current context and
// page.
func (m Model) renderShortcutHelp(screenWidth, screenHeight int) string {
	if m.shortcutHelp == nil {
		return ""
	}
	return m.shortcutHelp.View(m.styles.Styles, m.helpContext(), pageScope(m.page), screenWidth, screenHeight)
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

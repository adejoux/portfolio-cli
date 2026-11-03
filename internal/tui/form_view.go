package tui

import (
	"fmt"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/tuikit/textutil"
)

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
			line = "  " + textutil.TruncateANSI(line, contentW-2)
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
		m.hints(width, func() []string {
			pairs := []string{"tab", "next", "shift+tab", "previous", "enter", "choose/next", "ctrl+s", action}
			if !f.Import && !f.Project && (f.Kind == domain.KindIssue || f.Kind == domain.KindEpic) {
				pairs = append(pairs, "ctrl+g", "assist")
			}
			return append(pairs, "esc", "cancel")
		}()...),
	)
	if f.Editing && f.Kind == domain.KindEpic && strings.TrimSpace(f.Description) == "" {
		lines = append(lines, m.styles.Muted.Render("Ctrl+Y synthesize description from linked issues and projects"))
	}
	return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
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
			line = "  " + textutil.TruncateANSI(line, contentW-2)
		}
		lines = append(lines, line)
	}
	if len(ps.Filtered) == 0 {
		lines = append(lines, m.styles.Muted.Render("  No matching options"))
	}
	lines = append(lines, "",
		m.styles.Muted.Render(fmt.Sprintf("%d / %d matches", len(ps.Filtered), len(field.Options))),
		m.hints(width, "type", "filter", "↑/↓", "navigate", "enter", "select", "esc", "cancel"),
	)
	return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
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
	lines = append(lines, "", m.hints(width, "e", "edit", "enter", "open/select", "esc", "close"))
	return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
}

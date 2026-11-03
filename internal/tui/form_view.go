package tui

import (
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
	var extra []keyHint
	note := ""
	if f.Picker == nil {
		if !f.Import && !f.Project && (f.Kind == domain.KindIssue || f.Kind == domain.KindEpic) {
			extra = append(extra, keyHint{Key: "ctrl+g", Desc: "assist"})
		}
		if f.Editing && f.Kind == domain.KindEpic && strings.TrimSpace(f.Description) == "" {
			note = m.styles.Muted.Render("Ctrl+Y synthesize description from linked issues and projects")
		}
	}
	if note == "" {
		return f.View(m.styles.Styles, width, height, extra...)
	}
	return f.View(m.styles.Styles, width, max(1, height-1), extra...) + "\n" + note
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

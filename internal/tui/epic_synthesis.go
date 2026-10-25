package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

// epicEvidence is a bounded, local-only snapshot. The caller never writes it to disk.
func (m Model) epicEvidence(id string) (string, int, int) {
	var epic *domain.WorkItem
	for _, e := range m.epics {
		if e.ID == id {
			epic = e
			break
		}
	}
	if epic == nil {
		return "", 0, 0
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Epic: %s (ID: %s)\n", epic.Title, epic.ID)
	fmt.Fprintf(&b, "Status: %s; Labels: %s\n", epic.State, strings.Join(epic.Labels, ", "))
	if epic.Description != "" {
		fmt.Fprintf(&b, "Existing description: %s\n", limitEvidence(epic.Description, 1800))
	}
	// Resolve descendants by local IDs and avoid cycles.
	descendants := map[string]bool{id: true}
	for depth := 0; depth < 2; depth++ {
		for _, e := range m.epics {
			if descendants[e.Parent] {
				descendants[e.ID] = true
			}
		}
	}
	count := 0
	projectIDs := map[string]bool{}
	for _, issue := range m.issues {
		if !descendants[issue.Parent] {
			continue
		}
		if count >= 60 {
			break
		}
		count++
		projectIDs[issue.Project] = true
		fmt.Fprintf(&b, "\nIssue %d: %s [ID %s; project %s; state %s; status %s]\n%s\n", count, issue.Title, issue.ID, issue.Project, issue.State, issue.Status, limitEvidence(issue.Description, 1200))
	}
	projects := 0
	for _, p := range m.projects {
		if !projectIDs[p.ID] {
			continue
		}
		projects++
		fmt.Fprintf(&b, "\nProject %s: %s\n%s\n", p.ID, p.Name, limitEvidence(p.Description, 1600))
	}
	if count == 60 {
		b.WriteString("\nWarning: issue selection truncated to 60 items.\n")
	}
	return b.String(), count, projects
}

func limitEvidence(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	// Avoid splitting UTF-8 when limiting text.
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + " [truncated]"
}

// synthesizeSelectedEpic opens the edit form with the LLM synthesis assistant.
func (m Model) synthesizeSelectedEpic() (tea.Model, tea.Cmd) {
	r, ok := m.selected()
	if !ok || r.Synthetic || r.Kind != domain.KindEpic {
		m.err = fmt.Errorf("select an epic to synthesize")
		m.status = "Epic synthesis unavailable"
		return m, nil
	}
	if m.busy {
		m.status = "Wait for the current operation to finish"
		return m, nil
	}
	if !m.llmStatus.Available {
		m.err = fmt.Errorf("LLM assistant unavailable: check the LLM provider configuration")
		m.status = "Epic synthesis unavailable"
		return m, nil
	}
	item, err := m.itemsRepo.Find(domain.KindEpic, r.ID)
	if err != nil {
		m.err = err
		m.status = "Cannot load epic"
		return m, nil
	}
	if strings.TrimSpace(item.Description) != "" {
		m.err = fmt.Errorf("epic %q already has a description; synthesis only fills empty descriptions", item.Title)
		m.status = "Epic synthesis skipped"
		return m, nil
	}
	_, count, _ := m.epicEvidence(r.ID)
	if count == 0 {
		m.err = fmt.Errorf("epic %q has no linked local issues; import or attach issues before synthesis", item.Title)
		m.status = "Epic synthesis unavailable"
		return m, nil
	}
	form, err := m.newContextualEditForm()
	if err != nil {
		m.err = err
		m.status = "Cannot edit epic"
		return m, nil
	}
	m.createForm = form
	_ = prepareCreateForm(form)
	next, cmd := m.startEpicSynthesis()
	updated := next.(Model)
	if updated.createForm != nil && updated.createForm.Assistant == nil {
		updated.createForm = nil
		updated.err = fmt.Errorf("epic synthesis could not start: %s", updated.status)
		updated.status = "Epic synthesis unavailable"
	}
	return updated, cmd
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

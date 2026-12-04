package tui

import (
	"context"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/releasenotes"
	"github.com/adejoux/tuikit/textutil"
)

// releaseNotesDialog writes and publishes the release notes of a milestone.
// Opened with R on the Milestones page.
type releaseNotesDialog struct {
	Milestone    *domain.Milestone
	Delivered    int
	NotDelivered int
	Paths        map[releasenotes.Audience]string
	Exists       map[releasenotes.Audience]bool
	Running      string
	// ConfirmReplace is set after g when files exist: G replaces them.
	ConfirmReplace bool
	Warnings       []string
	Done           string
}

type releaseNotesResultMsg struct {
	milestone string
	outcome   releasenotes.Outcome
	err       error
}

type releaseNotesPublishedMsg struct {
	path string
	err  error
}

func (m Model) openReleaseNotesDialog() (tea.Model, tea.Cmd) {
	r, ok := m.selected()
	if !ok || r.Synthetic || r.Kind != domain.KindMilestone {
		m.status = "Select a milestone to write its release notes"
		return m, nil
	}
	milestone := m.findMilestone(r.ID)
	if milestone == nil {
		m.err = fmt.Errorf("local milestone %s not found; reload with r", r.ID)
		return m, nil
	}
	items := append(append([]*domain.WorkItem{}, m.epics...), m.issues...)
	evidence := releasenotes.Collect(m.cfg.ReleaseNotes, m.remote, milestone, items, m.projects)
	d := &releaseNotesDialog{
		Milestone: milestone, Delivered: len(evidence.Delivered), NotDelivered: len(evidence.NotDelivered),
		Paths: map[releasenotes.Audience]string{}, Exists: map[releasenotes.Audience]bool{},
	}
	d.refreshFiles(m)
	m.releaseNotes = d
	m.err = nil
	return m, nil
}

func (d *releaseNotesDialog) refreshFiles(m Model) {
	for _, audience := range releasenotes.Audiences {
		path := releasenotes.Path(m.cfg, d.Milestone, audience)
		d.Paths[audience] = path
		_, err := os.Stat(path)
		d.Exists[audience] = err == nil
	}
}

func (d *releaseNotesDialog) anyExists() bool {
	for _, exists := range d.Exists {
		if exists {
			return true
		}
	}
	return false
}

func (m Model) handleReleaseNotesKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	d := m.releaseNotes
	key := msg.String()
	if d.Running != "" {
		if key == "esc" || key == "q" {
			m.releaseNotes = nil
			m.status = "Release notes continue in the background"
		}
		return m, nil
	}
	switch key {
	case "esc", "q":
		m.releaseNotes = nil
		return m, nil
	case "g", "G", "shift+g":
		force := key != "g"
		if d.anyExists() && !force {
			d.ConfirmReplace = true
			return m, nil
		}
		if !m.llmStatus.Available {
			m.err = fmt.Errorf("LLM assistant unavailable: %s", m.llmStatus.Reason)
			return m, nil
		}
		if d.Delivered+d.NotDelivered == 0 {
			m.err = fmt.Errorf("no work item uses milestone %s", d.Milestone.Title)
			return m, nil
		}
		d.ConfirmReplace, d.Warnings, d.Done = false, nil, ""
		d.Running = "Writing the release notes… this can take a minute"
		m.err = nil
		return m, m.writeReleaseNotesCmd(d.Milestone, force)
	case "p":
		if !d.Exists[releasenotes.AudienceCustomers] {
			m.err = fmt.Errorf("write the customer notes before publishing them")
			return m, nil
		}
		d.Running = "Publishing…"
		return m, m.publishReleaseNotesCmd(d.Milestone)
	}
	return m, nil
}

func (m Model) writeReleaseNotesCmd(milestone *domain.Milestone, force bool) tea.Cmd {
	cfg, remote, generator := m.cfg, m.remote, m.llm
	id, title := milestone.ID, milestone.Title
	return func() tea.Msg {
		outcome, err := releasenotes.Run(context.Background(), generator, releasenotes.Options{
			Config: cfg, Milestone: id, Remote: remote, Force: force, Save: true,
		})
		return releaseNotesResultMsg{milestone: title, outcome: outcome, err: err}
	}
}

func (m Model) publishReleaseNotesCmd(milestone *domain.Milestone) tea.Cmd {
	cfg, id := m.cfg, milestone.ID
	return func() tea.Msg {
		path, err := releasenotes.Publish(cfg, id)
		return releaseNotesPublishedMsg{path: path, err: err}
	}
}

func (m Model) handleReleaseNotesResult(msg releaseNotesResultMsg) (tea.Model, tea.Cmd) {
	d := m.releaseNotes
	if msg.err != nil {
		m.err = msg.err
		m.status = "Release notes failed for " + msg.milestone
	} else {
		m.err = nil
		m.status = fmt.Sprintf("Wrote %d release %s for %s", len(msg.outcome.Paths), pluralWord(len(msg.outcome.Paths), "note"), msg.milestone)
		if n := len(msg.outcome.Warnings); n > 0 {
			m.status += fmt.Sprintf(" (%d %s)", n, pluralWord(n, "warning"))
		}
	}
	if d != nil {
		d.Running = ""
		d.Warnings = msg.outcome.Warnings
		if msg.err == nil {
			d.Done = "Written. Review and edit the files, then press p to publish the customer notes."
		}
		d.refreshFiles(m)
	}
	return m, nil
}

func (m Model) handleReleaseNotesPublished(msg releaseNotesPublishedMsg) (tea.Model, tea.Cmd) {
	if d := m.releaseNotes; d != nil {
		d.Running = ""
		if msg.err == nil {
			d.Done = "Published into the milestone description; the next sync pushes it to GitLab."
		}
	}
	if msg.err != nil {
		m.err = msg.err
		m.status = "Publishing failed"
		return m, nil
	}
	m.err = nil
	m.status = "Published the customer notes into the milestone description"
	return m, m.loadCmd()
}

func (m Model) renderReleaseNotesDialog(screenWidth, screenHeight int) string {
	d := m.releaseNotes
	frame := m.styles.Dialog
	dialogWidth := min(min(max(44, screenWidth-8), 90), screenWidth)
	inner := max(24, dialogWidth-frame.GetHorizontalFrameSize())
	lines := []string{m.dialogTitle("Release notes · "+d.Milestone.Title, inner), ""}
	lines = append(lines, fmt.Sprintf("%d delivered, %d not delivered", d.Delivered, d.NotDelivered), "")
	root := strings.TrimRight(m.cfg.Storage.Root, string(os.PathSeparator)) + string(os.PathSeparator)
	for _, audience := range releasenotes.Audiences {
		state := m.styles.Muted.Render("not written")
		if d.Exists[audience] {
			state = "written"
		}
		lines = append(lines, fmt.Sprintf("  %-10s %s  %s", audience, state, m.styles.Muted.Render(strings.TrimPrefix(d.Paths[audience], root))))
	}
	lines = append(lines, "")
	switch {
	case d.Running != "":
		lines = append(lines, d.Running)
	case d.ConfirmReplace:
		lines = append(lines, m.styles.Conflict.Render(wrapIndented("Existing files may hold your edits. Press G to replace them, esc to keep them.", inner-2, "")))
	case d.Done != "":
		lines = append(lines, wrapIndented(d.Done, inner-2, ""))
	}
	if n := len(d.Warnings); n > 0 {
		lines = append(lines, "", fmt.Sprintf("%d %s:", n, pluralWord(n, "warning")))
		const listed = 6
		for i, warning := range d.Warnings {
			if i == listed {
				lines = append(lines, m.styles.Muted.Render(fmt.Sprintf("  … and %d more", n-listed)))
				break
			}
			lines = append(lines, m.styles.Muted.Render("  "+warning))
		}
	}
	option := func(key, label, desc string) string {
		return "  " + m.styles.HelpAction.Render(textutil.PadRight(key, 4)) + m.styles.HelpDesc.Render(textutil.PadRight(label, 18)) + m.styles.Muted.Render(desc)
	}
	lines = append(lines, "")
	if d.anyExists() {
		lines = append(lines, option("G", "Regenerate", "replaces both files"))
	} else {
		lines = append(lines, option("g", "Generate", "internal and customer notes with the LLM"))
	}
	if d.Exists[releasenotes.AudienceCustomers] {
		lines = append(lines, option("p", "Publish", "customer notes into the milestone description"))
	}
	lines = append(lines, option("esc", "Close", ""))
	for i, line := range lines {
		lines[i] = textutil.TruncateANSI(line, inner)
	}
	return frame.Width(dialogWidth).Render(textutil.CropLines(strings.Join(lines, "\n"), 0, max(1, screenHeight-2-frame.GetVerticalFrameSize())))
}

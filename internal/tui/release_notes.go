package tui

import (
	"context"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/releasenotes"
	"github.com/adejoux/tuikit/editor"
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
	// Viewing is the audience whose notes are shown, or empty.
	Viewing releasenotes.Audience
	Scroll  int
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
	if d.Viewing != "" {
		return m.handleReleaseNotesViewerKey(key)
	}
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
	case "i", "c", "enter":
		audience := releasenotes.AudienceInternal
		if key == "c" || (key == "enter" && !d.Exists[audience]) {
			audience = releasenotes.AudienceCustomers
		}
		if !d.Exists[audience] {
			m.err = fmt.Errorf("the %s notes are not written yet: press g", audience)
			return m, nil
		}
		d.Viewing, d.Scroll = audience, 0
		m.err = nil
		return m, nil
	case "e":
		return m.editReleaseNotes(d, d.firstExisting())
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
			d.Done = "Written. Review them with i or c, edit with e, then press p to publish the customer notes."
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
	if d.Viewing != "" {
		return m.renderReleaseNotesViewer(screenWidth, screenHeight)
	}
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
	if d.Exists[releasenotes.AudienceInternal] {
		lines = append(lines, option("i", "View internal", "read the internal notes"))
	}
	if d.Exists[releasenotes.AudienceCustomers] {
		lines = append(lines, option("c", "View customers", "read the customer notes"))
	}
	if d.anyExists() {
		lines = append(lines, option("e", "Edit", "open the notes in your editor"))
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

func (d *releaseNotesDialog) firstExisting() releasenotes.Audience {
	for _, audience := range releasenotes.Audiences {
		if d.Exists[audience] {
			return audience
		}
	}
	return ""
}

// handleReleaseNotesViewerKey scrolls the notes, switches audience with tab,
// opens them in the external editor with e and goes back with esc.
func (m Model) handleReleaseNotesViewerKey(key string) (tea.Model, tea.Cmd) {
	d := m.releaseNotes
	page := max(1, m.height-8)
	switch key {
	case "esc", "q", "backspace":
		d.Viewing, d.Scroll = "", 0
	case "j", "down":
		d.Scroll++
	case "k", "up":
		d.Scroll--
	case "ctrl+d", "pgdown", "space", " ":
		d.Scroll += page / 2
	case "ctrl+u", "pgup":
		d.Scroll -= page / 2
	case "home", "g":
		d.Scroll = 0
	case "end", "G", "shift+g":
		d.Scroll = 1 << 20
	case "tab", "i", "c":
		next := releasenotes.AudienceInternal
		switch {
		case key == "c" || (key == "tab" && d.Viewing == releasenotes.AudienceInternal):
			next = releasenotes.AudienceCustomers
		}
		if d.Exists[next] {
			d.Viewing, d.Scroll = next, 0
		}
	case "e":
		return m.editReleaseNotes(d, d.Viewing)
	}
	d.Scroll = max(0, d.Scroll)
	return m, nil
}

// editReleaseNotes opens an audience's notes in the external editor; the
// dialog reads the files again when the editor returns.
func (m Model) editReleaseNotes(d *releaseNotesDialog, audience releasenotes.Audience) (tea.Model, tea.Cmd) {
	if audience == "" || !d.Exists[audience] {
		m.err = fmt.Errorf("no release notes to edit yet: press g")
		return m, nil
	}
	m.status = "Editing " + string(audience) + " release notes"
	return m, editor.Open(d.Paths[audience], 0)
}

// renderReleaseNotesViewer shows the saved notes of one audience, rendered
// like work item descriptions.
func (m Model) renderReleaseNotesViewer(screenWidth, screenHeight int) string {
	d := m.releaseNotes
	frame := m.styles.Dialog
	dialogWidth := min(max(44, screenWidth-4), screenWidth)
	inner := max(24, dialogWidth-frame.GetHorizontalFrameSize())
	height := max(3, screenHeight-2-frame.GetVerticalFrameSize())

	tabs := make([]string, 0, len(releasenotes.Audiences))
	for _, audience := range releasenotes.Audiences {
		label := string(audience)
		switch {
		case audience == d.Viewing:
			label = m.styles.HelpAction.Render("[" + label + "]")
		case !d.Exists[audience]:
			label = m.styles.Muted.Render(label + " (not written)")
		default:
			label = m.styles.Muted.Render(label)
		}
		tabs = append(tabs, label)
	}
	header := []string{m.dialogTitle("Release notes · "+d.Milestone.Title, inner), strings.Join(tabs, "  "), ""}
	footer := []string{"", m.hints(inner, "j/k", "scroll", "tab", "switch", "e", "edit", "esc", "back")}

	var body string
	raw, err := os.ReadFile(d.Paths[d.Viewing])
	switch {
	case err != nil:
		body = m.styles.Conflict.Render(err.Error())
	default:
		body = m.markdownRenderer.Render("release-notes:"+string(d.Viewing), stripGenerationComment(string(raw)), max(20, inner-2), m.theme.Name, m.markdownMode)
	}
	bodyLines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	visible := max(1, height-len(header)-len(footer))
	d.Scroll = min(d.Scroll, max(0, len(bodyLines)-visible))
	end := min(len(bodyLines), d.Scroll+visible)
	shown := append([]string{}, bodyLines[d.Scroll:end]...)
	for len(shown) < visible {
		shown = append(shown, "")
	}
	if len(bodyLines) > visible {
		footer[0] = m.styles.Muted.Render(fmt.Sprintf("lines %d-%d of %d", d.Scroll+1, end, len(bodyLines)))
	}
	lines := append(append(header, shown...), footer...)
	for i, line := range lines {
		lines[i] = textutil.TruncateANSI(line, inner)
	}
	return frame.Width(dialogWidth).Render(strings.Join(lines, "\n"))
}

// stripGenerationComment hides the generation comment, which only matters
// in the file.
func stripGenerationComment(content string) string {
	trimmed := strings.TrimLeft(content, " \t\r\n")
	if strings.HasPrefix(trimmed, "<!--") {
		if end := strings.Index(trimmed, "-->"); end >= 0 {
			return strings.TrimLeft(trimmed[end+3:], "\r\n")
		}
	}
	return content
}

// releaseNotesDetailLines tells, in the milestone details, which release
// notes are written.
func (m Model) releaseNotesDetailLines(id string, width int) []string {
	milestone := m.findMilestone(id)
	if milestone == nil {
		return nil
	}
	var states []string
	written := false
	for _, audience := range releasenotes.Audiences {
		if _, err := os.Stat(releasenotes.Path(m.cfg, milestone, audience)); err == nil {
			written = true
			states = append(states, string(audience)+" ✓")
		} else {
			states = append(states, m.styles.Muted.Render(string(audience)+" –"))
		}
	}
	hint := "write"
	if written {
		hint = "view, edit, publish"
	}
	return []string{"", m.styles.Heading.Render("Release notes"), strings.Join(states, "  "), m.hints(width, "R", hint)}
}

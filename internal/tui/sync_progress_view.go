package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

// syncRun is the visual state of one synchronization: the ordered steps, a
// live tally of item outcomes and the most recent items. It is drawn as a
// dialog over the sync view while the run is in progress and as a summary
// when it ends.
type syncRun struct {
	Remote   string
	Steps    []syncStep
	Started  time.Time
	Finished time.Time
	Tally    map[portfoliosync.ItemOutcome]int
	Recent   []syncRecentItem
	Err      error
	Result   portfoliosync.ApplyResult
	Hidden   bool
	Frame    int
}

type syncStepState int

const (
	stepPending syncStepState = iota
	stepRunning
	stepDone
	stepFailed
)

type syncStep struct {
	Phase         portfoliosync.ProgressPhase
	Label         string
	State         syncStepState
	Started       time.Time
	Finished      time.Time
	Current       int
	Total         int
	Indeterminate bool
	Message       string
}

type syncRecentItem struct {
	Outcome portfoliosync.ItemOutcome
	Title   string
}

const syncRecentItems = 3

// syncStepLabels names the steps in the order they run.
var syncStepLabels = []struct {
	Phase portfoliosync.ProgressPhase
	Label string
}{
	{portfoliosync.ProgressCollections, "Tracked collections"},
	{portfoliosync.ProgressPrepare, "Prepare"},
	{portfoliosync.ProgressMilestones, "Milestones"},
	{portfoliosync.ProgressSummaries, "Scan GitLab"},
	{portfoliosync.ProgressDetails, "Read changes"},
	{portfoliosync.ProgressItems, "Apply changes"},
	{portfoliosync.ProgressFinalize, "Save state"},
}

func newSyncRun(remote string, withCollections bool, now time.Time) *syncRun {
	run := &syncRun{Remote: remote, Started: now, Tally: map[portfoliosync.ItemOutcome]int{}}
	for _, s := range syncStepLabels {
		if s.Phase == portfoliosync.ProgressCollections && !withCollections {
			continue
		}
		run.Steps = append(run.Steps, syncStep{Phase: s.Phase, Label: s.Label})
	}
	return run
}

func (r *syncRun) done() bool { return !r.Finished.IsZero() }

// apply records a progress event: steps before the event's step are done,
// the event's step is running with the event's counts.
func (r *syncRun) apply(event portfoliosync.ProgressEvent, now time.Time) {
	index := -1
	for i := range r.Steps {
		if r.Steps[i].Phase == event.Phase {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	for i := 0; i < index; i++ {
		r.Steps[i].complete(now)
	}
	step := &r.Steps[index]
	if step.State == stepPending {
		step.State = stepRunning
		step.Started = now
	}
	step.Current, step.Total, step.Indeterminate = event.Current, event.Total, event.Indeterminate
	if strings.TrimSpace(event.Message) != "" {
		step.Message = event.Message
	}
	if event.Outcome != "" {
		r.Tally[event.Outcome]++
		if event.Outcome != portfoliosync.OutcomeUnchanged {
			r.Recent = append([]syncRecentItem{{Outcome: event.Outcome, Title: event.ItemTitle}}, r.Recent...)
			if len(r.Recent) > syncRecentItems {
				r.Recent = r.Recent[:syncRecentItems]
			}
		}
	}
}

func (s *syncStep) complete(now time.Time) {
	if s.State == stepDone || s.State == stepFailed {
		return
	}
	if s.Started.IsZero() {
		s.Started = now
	}
	s.State = stepDone
	s.Finished = now
}

// finish ends the run. On success every step is done; on error the running
// step is marked failed and later steps stay pending.
func (r *syncRun) finish(result portfoliosync.ApplyResult, err error, now time.Time) {
	r.Finished = now
	r.Result = result
	r.Err = err
	if err == nil {
		for i := range r.Steps {
			r.Steps[i].complete(now)
		}
		return
	}
	for i := range r.Steps {
		if r.Steps[i].State == stepRunning {
			r.Steps[i].State = stepFailed
			r.Steps[i].Finished = now
			return
		}
	}
	// Failed before the first event: the first step failed.
	if len(r.Steps) > 0 && r.Steps[0].State == stepPending {
		r.Steps[0].State = stepFailed
		r.Steps[0].Started, r.Steps[0].Finished = r.Started, now
	}
}

// current returns the running step, if any.
func (r *syncRun) current() (syncStep, int, bool) {
	for i, s := range r.Steps {
		if s.State == stepRunning {
			return s, i, true
		}
	}
	return syncStep{}, 0, false
}

type syncTickMsg struct{}

const syncTickInterval = 100 * time.Millisecond

func syncTick() tea.Cmd {
	return tea.Tick(syncTickInterval, func(time.Time) tea.Msg { return syncTickMsg{} })
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (r *syncRun) spinner() string { return spinnerFrames[r.Frame%len(spinnerFrames)] }

// outcomeStyle maps an item outcome to its glyph, label and colour.
func (m Model) outcomeStyle(outcome portfoliosync.ItemOutcome) (string, string, lipgloss.Style) {
	switch outcome {
	case portfoliosync.OutcomeCreated:
		return "+", "created", m.styles.Push
	case portfoliosync.OutcomeUpdated:
		return "~", "updated", m.styles.Push
	case portfoliosync.OutcomeClosed:
		return "✓", "closed", m.styles.Push
	case portfoliosync.OutcomePulled:
		return "↓", "pulled", m.styles.Pull
	case portfoliosync.OutcomeBlocked:
		return "⊘", "blocked", m.styles.Conflict
	case portfoliosync.OutcomeFailed:
		return "✕", "failed", m.styles.Error
	default:
		return "=", "unchanged", m.styles.Muted
	}
}

// gradientBar draws a width-cell progress bar whose filled part fades from
// the dialog gradient's first colour to its second, like Crush's dialogs.
func (m Model) gradientBar(fraction float64, width int) string {
	if width <= 0 {
		return ""
	}
	if fraction < 0 {
		fraction = 0
	} else if fraction > 1 {
		fraction = 1
	}
	filled := int(fraction*float64(width) + 0.5)
	var b strings.Builder
	if filled > 0 {
		colors := lipgloss.Blend1D(filled, m.styles.DialogGradFrom, m.styles.DialogGradTo)
		for i := 0; i < filled; i++ {
			var c color.Color = m.styles.DialogGradFrom
			if i < len(colors) && colors[i] != nil {
				c = colors[i]
			}
			b.WriteString(lipgloss.NewStyle().Foreground(c).Render("━"))
		}
	}
	b.WriteString(m.styles.HelpSeparator.Render(strings.Repeat("─", width-filled)))
	return b.String()
}

func formatElapsed(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// renderSyncRun renders the progress dialog.
func (m Model) renderSyncRun(screenWidth, screenHeight int, now time.Time) string {
	r := m.syncRun
	if r == nil {
		return ""
	}
	frame := m.styles.Dialog
	switch {
	case r.done() && r.Err != nil:
		frame = frame.BorderForeground(m.theme.Danger)
	case r.done() && r.Result.Failed > 0:
		frame = frame.BorderForeground(m.theme.Conflict)
	}
	dialogWidth := min(max(40, screenWidth-8), 76)
	dialogWidth = min(dialogWidth, screenWidth)
	inner := max(20, dialogWidth-frame.GetHorizontalFrameSize())

	end := now
	if r.done() {
		end = r.Finished
	}
	title := "Synchronizing"
	switch {
	case r.done() && r.Err != nil:
		title = "Sync stopped"
	case r.done():
		title = "Sync complete"
	}
	if r.Remote != "" {
		title += " · " + r.Remote
	}
	clock := m.styles.Muted.Render(formatElapsed(end.Sub(r.Started)))
	lines := []string{m.dialogTitle(title, inner-lipgloss.Width(clock)-1) + " " + clock, ""}

	labelWidth := 0
	for _, s := range r.Steps {
		labelWidth = max(labelWidth, lipgloss.Width(s.Label))
	}
	for _, s := range r.Steps {
		lines = append(lines, m.renderSyncStep(r, s, labelWidth, inner, end))
	}

	// Live tally of item outcomes.
	var tally []string
	for _, outcome := range []portfoliosync.ItemOutcome{
		portfoliosync.OutcomeCreated, portfoliosync.OutcomeUpdated, portfoliosync.OutcomeClosed,
		portfoliosync.OutcomePulled, portfoliosync.OutcomeBlocked, portfoliosync.OutcomeFailed,
	} {
		n := r.Tally[outcome]
		if n == 0 && outcome != portfoliosync.OutcomeFailed && outcome != portfoliosync.OutcomeBlocked {
			continue
		}
		glyph, label, style := m.outcomeStyle(outcome)
		if n == 0 {
			style = m.styles.Muted
		}
		tally = append(tally, style.Render(glyph)+" "+m.styles.HelpAction.Render(fmt.Sprint(n))+" "+m.styles.HelpDesc.Render(label))
	}
	tallyLine := "  " + strings.Join(tally, "   ")
	if n := r.Tally[portfoliosync.OutcomeUnchanged]; n > 0 {
		unchanged := "   " + m.styles.Muted.Render(fmt.Sprintf("= %d unchanged", n))
		if lipgloss.Width(tallyLine+unchanged) <= inner {
			tallyLine += unchanged
		}
	}
	lines = append(lines, "", tallyLine)

	switch {
	case r.done() && r.Err != nil:
		lines = append(lines, "", m.styles.Error.Render("  ✕ ")+wrapIndented(r.Err.Error(), inner-4, "    "))
	case r.done() && r.Result.Failed+r.Result.Blocked > 0:
		lines = append(lines, "", m.styles.Muted.Render("  Rows marked BLOCKED or FAILED stay in the plan; select one to see why."))
	case len(r.Recent) > 0:
		lines = append(lines, "")
		for _, item := range r.Recent {
			glyph, label, style := m.outcomeStyle(item.Outcome)
			lines = append(lines, "  "+style.Render(glyph)+" "+m.styles.HelpDesc.Render(padRight(label, 9))+" "+truncate(item.Title, max(8, inner-16)))
		}
	}

	var footer string
	if r.done() {
		footer = m.renderKeyHints([]keyHint{{Key: "enter", Desc: "close"}}, nil, inner)
	} else {
		footer = m.renderKeyHints([]keyHint{{Key: "esc", Desc: "run in background"}}, nil, inner)
	}
	lines = append(lines, "", footer)
	for i, line := range lines {
		lines[i] = truncateANSI(line, inner)
	}
	return frame.Width(dialogWidth).Render(cropLinesFrom(strings.Join(lines, "\n"), 0, max(1, screenHeight-2-frame.GetVerticalFrameSize())))
}

func (m Model) renderSyncStep(r *syncRun, s syncStep, labelWidth, width int, now time.Time) string {
	var icon string
	labelStyle := m.styles.HelpAction
	switch s.State {
	case stepDone:
		icon = m.styles.Open.Render("✓")
	case stepFailed:
		icon = m.styles.Error.Render("✕")
	case stepRunning:
		icon = m.styles.DialogTitle.Render(r.spinner())
		labelStyle = m.styles.DialogTitle
	default:
		icon = m.styles.Muted.Render("·")
		labelStyle = m.styles.Muted
	}
	line := "  " + icon + "  " + labelStyle.Render(padRight(s.Label, labelWidth)) + "  "

	duration := ""
	if s.State == stepDone || s.State == stepFailed {
		duration = formatElapsed(s.Finished.Sub(s.Started))
	} else if s.State == stepRunning {
		duration = formatElapsed(now.Sub(s.Started))
	}
	durationWidth := 6
	room := max(0, width-lipgloss.Width(line)-durationWidth-1)

	var middle string
	switch s.State {
	case stepRunning:
		count := ""
		if s.Total > 0 && !s.Indeterminate {
			count = fmt.Sprintf(" %d/%d", s.Current, s.Total)
		}
		barWidth := max(0, min(24, room-lipgloss.Width(count)-1))
		fraction := 0.0
		if s.Total > 0 {
			fraction = float64(s.Current) / float64(s.Total)
		}
		if s.Indeterminate || s.Total == 0 {
			// Sweep a short segment across the bar while the size is unknown.
			fraction = -1
		}
		if fraction < 0 {
			middle = m.sweepBar(r.Frame, barWidth)
		} else {
			middle = m.gradientBar(fraction, barWidth)
		}
		middle += m.styles.HelpDesc.Render(count)
	case stepDone:
		if s.Total > 0 && !s.Indeterminate {
			middle = m.styles.HelpDesc.Render(stepSummary(s))
		}
	case stepFailed:
		if s.Total > 0 && !s.Indeterminate {
			middle = m.styles.HelpDesc.Render(fmt.Sprintf("stopped at %d/%d", s.Current, s.Total))
		}
	}
	middle = truncateANSI(middle, room)
	pad := max(1, width-lipgloss.Width(line)-lipgloss.Width(middle)-lipgloss.Width(duration))
	return line + middle + strings.Repeat(" ", pad) + m.styles.Muted.Render(duration)
}

// sweepBar animates an indeterminate bar.
func (m Model) sweepBar(frame, width int) string {
	if width <= 0 {
		return ""
	}
	segment := max(3, width/4)
	span := width + segment
	head := frame % span
	var b strings.Builder
	for i := 0; i < width; i++ {
		if i <= head && i > head-segment {
			b.WriteString(m.styles.DialogTitle.Render("━"))
		} else {
			b.WriteString(m.styles.HelpSeparator.Render("─"))
		}
	}
	return b.String()
}

func stepSummary(s syncStep) string {
	switch s.Phase {
	case portfoliosync.ProgressSummaries, portfoliosync.ProgressDetails, portfoliosync.ProgressItems:
		return fmt.Sprintf("%d %s", s.Total, pluralWord(s.Total, "item"))
	case portfoliosync.ProgressCollections:
		return fmt.Sprintf("%d imported", s.Total)
	}
	return ""
}

func pluralWord(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// wrapIndented wraps text to width, indenting continuation lines.
func wrapIndented(text string, width int, indent string) string {
	if width <= 10 {
		return text
	}
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		if line != "" && lipgloss.Width(line)+1+lipgloss.Width(word) > width {
			lines = append(lines, line)
			line = word
			continue
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"+indent)
}

// syncRunStatus is the one-line status shown while the dialog is hidden.
func (m Model) syncRunStatus() string {
	r := m.syncRun
	step, index, ok := r.current()
	if !ok {
		return r.spinner() + " Synchronizing…"
	}
	count := ""
	if step.Total > 0 && !step.Indeterminate {
		count = fmt.Sprintf(" %d/%d", step.Current, step.Total)
	}
	return fmt.Sprintf("%s Step %d/%d · %s%s", r.spinner(), index+1, len(r.Steps), step.Label, count)
}

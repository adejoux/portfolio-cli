package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/service"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/tuikit/textutil"
)

// deleteDialog confirms the deletion of local work items or of a milestone.
// Opened with X on a Sync row whose GitLab item is missing, it also offers to
// unlink the item instead; opened with D on Issues, Epics, Portfolio or
// Milestones, it only deletes.
type deleteDialog struct {
	Targets []*domain.WorkItem
	// Milestone is set instead of Targets when a milestone is deleted;
	// MilestoneItems are the work items that lose it.
	Milestone      *domain.Milestone
	MilestoneItems []*domain.WorkItem
	// Missing is set when the targets' GitLab items are no longer returned.
	Missing bool
	// AllMissing are every missing item of the sync plan, offered with "a"
	// when the dialog was opened on one of them.
	AllMissing []*domain.WorkItem
	Children   []*domain.WorkItem
	Dependents []*domain.WorkItem
}

type deleteResultMsg struct {
	deleted   []string
	milestone string
	unlinked  []string
	trash     string
	err       error
}

// remoteMissingRow reports whether a Sync row is blocked because its GitLab
// item is no longer returned.
func remoteMissingRow(r row) bool {
	return !r.Synthetic && portfoliosync.Change{Action: r.Action, Fields: r.Fields}.IsRemoteMissing()
}

func (m Model) newDeleteDialog(targets []*domain.WorkItem, missing bool) *deleteDialog {
	d := &deleteDialog{Targets: targets, Missing: missing}
	d.computeImpact(append(append([]*domain.WorkItem{}, m.epics...), m.issues...))
	return d
}

// computeImpact lists the items that lose a parent or a dependency, leaving
// out items that are deleted too.
func (d *deleteDialog) computeImpact(all []*domain.WorkItem) {
	d.Children, d.Dependents = nil, nil
	deleted := map[string]bool{}
	for _, target := range d.Targets {
		deleted[target.ID] = true
	}
	refers := func(value string) bool {
		value = strings.TrimSpace(value)
		for _, target := range d.Targets {
			if value != "" && (value == target.ID || value == target.Slug) {
				return true
			}
		}
		return false
	}
	for _, item := range all {
		if item == nil || deleted[item.ID] {
			continue
		}
		if refers(item.Parent) {
			d.Children = append(d.Children, item)
		}
		if slices.ContainsFunc(item.DependsOn, refers) {
			d.Dependents = append(d.Dependents, item)
		}
	}
}

// openMissingItemDialog handles X on the Sync page.
func (m Model) openMissingItemDialog() (tea.Model, tea.Cmd) {
	r, ok := m.selected()
	if !ok || !remoteMissingRow(r) {
		m.status = "Select a row whose GitLab item is missing (remote missing)"
		return m, nil
	}
	item := m.findWorkItem(r.ID)
	if item == nil {
		m.err = fmt.Errorf("local %s %s not found; reload with r", r.Kind, r.ID)
		return m, nil
	}
	dialog := m.newDeleteDialog([]*domain.WorkItem{item}, true)
	for _, other := range m.rows {
		if remoteMissingRow(other) {
			if candidate := m.findWorkItem(other.ID); candidate != nil {
				dialog.AllMissing = append(dialog.AllMissing, candidate)
			}
		}
	}
	m.deleteDialog = dialog
	m.err = nil
	return m, nil
}

// openDeleteDialog handles D on Issues, Epics, Portfolio and Milestones.
func (m Model) openDeleteDialog() (tea.Model, tea.Cmd) {
	r, ok := m.selected()
	if ok && !r.Synthetic && r.Kind == domain.KindMilestone {
		return m.openMilestoneDeleteDialog(r.ID)
	}
	if !ok || r.Synthetic || (r.Kind != domain.KindIssue && r.Kind != domain.KindEpic) {
		m.status = "Select an issue, an epic or a milestone to delete"
		return m, nil
	}
	item := m.findWorkItem(r.ID)
	if item == nil {
		m.err = fmt.Errorf("local %s %s not found; reload with r", r.Kind, r.ID)
		return m, nil
	}
	m.deleteDialog = m.newDeleteDialog([]*domain.WorkItem{item}, false)
	m.err = nil
	return m, nil
}

func (m Model) openMilestoneDeleteDialog(id string) (tea.Model, tea.Cmd) {
	milestone := m.findMilestone(id)
	if milestone == nil {
		m.err = fmt.Errorf("local milestone %s not found; reload with r", id)
		return m, nil
	}
	d := &deleteDialog{Milestone: milestone}
	for _, item := range append(append([]*domain.WorkItem{}, m.epics...), m.issues...) {
		if item != nil && milestoneRefersTo(item.Milestone, milestone) {
			d.MilestoneItems = append(d.MilestoneItems, item)
		}
	}
	m.deleteDialog = d
	m.err = nil
	return m, nil
}

// milestoneRefersTo matches a work item's milestone field by ID, slug or
// title, as sync resolves it.
func milestoneRefersTo(value string, milestone *domain.Milestone) bool {
	value = strings.TrimSpace(value)
	return value != "" && (value == milestone.ID || value == milestone.Slug || strings.EqualFold(value, milestone.Title))
}

func (m Model) handleDeleteDialogKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	d := m.deleteDialog
	if m.busy {
		return m, nil
	}
	switch msg.String() {
	case "esc", "q":
		m.deleteDialog = nil
		m.status = "Deletion cancelled"
	case "a":
		if d.Missing && len(d.AllMissing) > 1 {
			if len(d.Targets) == len(d.AllMissing) {
				d.Targets = d.Targets[:1]
			} else {
				d.Targets = append([]*domain.WorkItem(nil), d.AllMissing...)
			}
			d.computeImpact(append(append([]*domain.WorkItem{}, m.epics...), m.issues...))
		}
	case "o":
		if d.Missing && len(d.Targets) > 0 {
			if url := d.Targets[0].Remotes[m.remote].URL; url != "" {
				return m, openBrowserCmd(url)
			}
			m.status = "No GitLab URL recorded for this item"
		}
	case "d", "enter":
		if msg.String() == "enter" && d.Missing {
			// Enter is ambiguous between deleting and unlinking.
			return m, nil
		}
		m.busy = true
		if d.Milestone != nil {
			m.status = "Deleting milestone " + d.Milestone.Title + "…"
			return m, m.deleteMilestoneCmd(d.Milestone)
		}
		m.status = fmt.Sprintf("Deleting %d %s…", len(d.Targets), pluralWord(len(d.Targets), "item"))
		return m, m.deleteWorkItemsCmd(d.Targets, false)
	case "u":
		if d.Missing {
			m.busy = true
			m.status = fmt.Sprintf("Unlinking %d %s…", len(d.Targets), pluralWord(len(d.Targets), "item"))
			return m, m.deleteWorkItemsCmd(d.Targets, true)
		}
	}
	return m, nil
}

// deleteWorkItemsCmd deletes, or unlinks from the current remote, each target.
// It stops at the first failure and reports what was done before it.
func (m Model) deleteWorkItemsCmd(targets []*domain.WorkItem, unlink bool) tea.Cmd {
	svc, remote := m.itemService, m.remote
	targets = append([]*domain.WorkItem(nil), targets...)
	return func() tea.Msg {
		var msg deleteResultMsg
		for _, target := range targets {
			if unlink {
				if _, err := svc.UnlinkWorkItem(target.Kind, target.ID, remote); err != nil {
					msg.err = fmt.Errorf("unlink %s %s: %w", target.Kind, target.ID, err)
					return msg
				}
				msg.unlinked = append(msg.unlinked, target.ID)
				continue
			}
			result, err := svc.DeleteWorkItem(target.Kind, target.ID)
			if err != nil {
				msg.err = fmt.Errorf("delete %s %s: %w", target.Kind, target.ID, err)
				return msg
			}
			msg.deleted = append(msg.deleted, target.ID)
			msg.trash = result.TrashPath
		}
		return msg
	}
}

// deleteMilestoneCmd removes the milestone from its work items and moves it
// to the trash.
func (m Model) deleteMilestoneCmd(milestone *domain.Milestone) tea.Cmd {
	svc, id, title := m.itemService, milestone.ID, milestone.Title
	return func() tea.Msg {
		result, err := svc.DeleteMilestoneAndDetach(id)
		if err != nil {
			return deleteResultMsg{err: fmt.Errorf("delete milestone %s: %w", id, err)}
		}
		return deleteResultMsg{milestone: title, deleted: []string{id}, trash: result.TrashPath}
	}
}

func (m Model) handleDeleteResult(msg deleteResultMsg) (tea.Model, tea.Cmd) {
	m.busy = false
	m.deleteDialog = nil
	done := len(msg.deleted) + len(msg.unlinked)
	if m.page == PageSync {
		m.removeAppliedSyncRows(append(append([]string{}, msg.deleted...), msg.unlinked...))
		// An unlinked item is planned again as a creation.
		m.syncReplanAfterLoad = len(msg.unlinked) > 0
		m.rebuildRows()
	}
	switch {
	case msg.err != nil:
		m.err = msg.err
		m.status = fmt.Sprintf("Stopped after %d %s", done, pluralWord(done, "item"))
	case msg.milestone != "":
		m.err = nil
		m.status = fmt.Sprintf("Deleted milestone %s; file moved to %s", msg.milestone, service.TrashDir)
	case len(msg.unlinked) > 0:
		m.err = nil
		m.status = fmt.Sprintf("Unlinked %d %s from %s; the next sync recreates them", len(msg.unlinked), pluralWord(len(msg.unlinked), "item"), m.remote)
	default:
		m.err = nil
		m.status = fmt.Sprintf("Deleted %d %s; files moved to %s", len(msg.deleted), pluralWord(len(msg.deleted), "item"), service.TrashDir)
	}
	if done == 0 {
		return m, nil
	}
	m.importResultStatus, m.importResultErr = m.status, m.err
	return m, m.loadCmd()
}

func (m Model) renderDeleteDialog(screenWidth, screenHeight int) string {
	d := m.deleteDialog
	frame := m.styles.Dialog.BorderForeground(m.theme.Danger)
	dialogWidth := min(min(max(44, screenWidth-8), 80), screenWidth)
	inner := max(24, dialogWidth-frame.GetHorizontalFrameSize())
	if d.Milestone != nil {
		return frame.Width(dialogWidth).Render(textutil.CropLines(strings.Join(m.milestoneDeleteLines(d, inner), "\n"), 0, max(1, screenHeight-2-frame.GetVerticalFrameSize())))
	}

	title := "Delete local item"
	if len(d.Targets) > 1 {
		title = fmt.Sprintf("Delete %d local items", len(d.Targets))
	}
	if d.Missing {
		title = "GitLab item missing"
		if len(d.Targets) > 1 {
			title = fmt.Sprintf("%d GitLab items missing", len(d.Targets))
		}
	}
	lines := []string{m.dialogTitle(title, inner), ""}

	const listed = 5
	for i, target := range d.Targets {
		if i == listed {
			lines = append(lines, m.styles.Muted.Render(fmt.Sprintf("  … and %d more", len(d.Targets)-listed)))
			break
		}
		ref := target.Remotes[m.remote].Reference
		if ref != "" && target.Project != "" {
			ref += " in " + target.Project
		}
		line := "  " + m.kindSymbol(row{Kind: target.Kind, State: target.State}) + " " + target.Title
		if ref != "" {
			line += m.styles.Muted.Render(" (" + ref + ")")
		}
		lines = append(lines, textutil.TruncateANSI(line, inner))
	}
	lines = append(lines, "")
	if d.Missing {
		lines = append(lines, wrapIndented("GitLab no longer returns these items: they may have been deleted, moved, or become inaccessible to your token.", inner-2, ""))
	} else if slices.ContainsFunc(d.Targets, func(item *domain.WorkItem) bool { return item.Remotes[m.remote].ID != "" }) {
		lines = append(lines, m.styles.Conflict.Render(wrapIndented("Linked to GitLab: only the local file is deleted, the GitLab item is kept.", inner-2, "")))
	}
	if n := len(d.Children); n > 0 {
		lines = append(lines, fmt.Sprintf("%d %s %s%s.", n, pluralWord(n, "item"), verbFor(n, "loses its parent", "lose their parent"), linkedNote(d.Children, m.remote)))
	}
	if n := len(d.Dependents); n > 0 {
		lines = append(lines, fmt.Sprintf("%d %s %s.", n, pluralWord(n, "item"), verbFor(n, "loses a dependency", "lose a dependency")))
	}
	lines = append(lines, "")

	option := func(key, label, desc string) string {
		return "  " + m.styles.HelpAction.Render(textutil.PadRight(key, 4)) + m.styles.HelpDesc.Render(textutil.PadRight(label, 16)) + m.styles.Muted.Render(desc)
	}
	lines = append(lines, option("d", "Delete locally", "moves the files to "+service.TrashDir))
	if d.Missing {
		lines = append(lines, option("u", "Unlink", "keeps them; the next sync recreates them in GitLab"))
		lines = append(lines, option("o", "Open in GitLab", "check before deciding"))
		if len(d.AllMissing) > 1 {
			if len(d.Targets) == len(d.AllMissing) {
				lines = append(lines, option("a", "Only this one", "act on the selected row only"))
			} else {
				lines = append(lines, option("a", fmt.Sprintf("All %d missing", len(d.AllMissing)), "act on every missing item of the plan"))
			}
		}
	}
	lines = append(lines, option("esc", "Cancel", "keep everything as it is"))
	for i, line := range lines {
		lines[i] = textutil.TruncateANSI(line, inner)
	}
	return frame.Width(dialogWidth).Render(textutil.CropLines(strings.Join(lines, "\n"), 0, max(1, screenHeight-2-frame.GetVerticalFrameSize())))
}

func (m Model) milestoneDeleteLines(d *deleteDialog, inner int) []string {
	milestone := d.Milestone
	lines := []string{m.dialogTitle("Delete local milestone", inner), ""}
	line := "  " + m.kindSymbol(row{Kind: domain.KindMilestone, State: milestone.State}) + " " + milestone.Title
	if ref := milestone.Remotes[m.remote].Reference; ref != "" {
		line += m.styles.Muted.Render(" (" + ref + ")")
	}
	lines = append(lines, line, "")
	if milestone.Remotes[m.remote].ID != "" {
		lines = append(lines, m.styles.Conflict.Render(wrapIndented("Linked to GitLab: only the local file is deleted, the GitLab milestone is kept and is no longer synchronized.", inner-2, "")))
	}
	if n := len(d.MilestoneItems); n > 0 {
		lines = append(lines, fmt.Sprintf("%d %s %s%s.", n, pluralWord(n, "item"), verbFor(n, "loses its milestone", "lose their milestone"), linkedNote(d.MilestoneItems, m.remote)))
	}
	option := func(key, label, desc string) string {
		return "  " + m.styles.HelpAction.Render(textutil.PadRight(key, 4)) + m.styles.HelpDesc.Render(textutil.PadRight(label, 16)) + m.styles.Muted.Render(desc)
	}
	lines = append(lines, "",
		option("d", "Delete locally", "moves the file to "+service.TrashDir),
		option("esc", "Cancel", "keep everything as it is"))
	for i, line := range lines {
		lines[i] = textutil.TruncateANSI(line, inner)
	}
	return lines
}

func verbFor(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

func linkedNote(items []*domain.WorkItem, remote string) string {
	for _, item := range items {
		if item.Remotes[remote].ID != "" {
			return " (pushed to GitLab on the next sync)"
		}
	}
	return ""
}

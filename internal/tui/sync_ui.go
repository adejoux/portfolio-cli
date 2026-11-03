package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/tuikit/textutil"
)

type syncExecutionStatus string

const (
	syncExecutionSyncing syncExecutionStatus = "syncing"
	syncExecutionSynced  syncExecutionStatus = "synced"
	syncExecutionFailed  syncExecutionStatus = "failed"
	syncExecutionBlocked syncExecutionStatus = "blocked"
)

type syncExecutionState struct {
	Status syncExecutionStatus
	Error  string
}

type syncBatchRequest struct {
	ItemIDs            []string
	RowIDs             []string
	IncludeCollections bool
	Global             bool
	LocalCount         int
	RemoteCount        int
	UnresolvedCount    int
	BlockedCount       int
}

func (r syncBatchRequest) readyCount() int {
	return len(r.RowIDs)
}

func (m Model) buildSyncBatch(global bool) syncBatchRequest {
	request := syncBatchRequest{Global: global}
	currentID := ""
	if !global && len(m.syncSelected) == 0 {
		if current, ok := m.selected(); ok {
			currentID = current.ID
		}
	}
	seenItems := map[string]bool{}
	seenRows := map[string]bool{}
	for _, r := range m.syncRows() {
		if !global {
			selected := m.syncSelected[r.ID]
			if len(m.syncSelected) == 0 {
				selected = r.ID == currentID
			}
			if !selected {
				continue
			}
		}

		if r.CollectionAction != "" {
			if global {
				if r.CollectionAction == portfoliosync.CollectionBlocked {
					request.BlockedCount++
					continue
				}
				request.IncludeCollections = true
				request.RemoteCount++
				appendUnique(&request.RowIDs, seenRows, r.ID)
			}
			continue
		}
		source := m.sourceOverrides[r.ID]
		switch r.Action {
		case portfoliosync.ActionBlocked:
			_, hasDependencyResolution := m.dependencyResolutions[r.ID]
			if source != portfoliosync.SourceGitLab && !hasDependencyResolution {
				request.BlockedCount++
				continue
			}
			if source == portfoliosync.SourceGitLab {
				request.RemoteCount++
			} else {
				request.LocalCount++
			}
		case portfoliosync.ActionConflict:
			switch source {
			case portfoliosync.SourceLocal:
				request.LocalCount++
			case portfoliosync.SourceGitLab:
				request.RemoteCount++
			default:
				switch m.resolutions[r.ID] {
				case portfoliosync.ConflictLocal:
					request.LocalCount++
				case portfoliosync.ConflictRemote:
					request.RemoteCount++
				default:
					request.UnresolvedCount++
					continue
				}
			}
		case portfoliosync.ActionPull:
			if source == portfoliosync.SourceLocal {
				request.LocalCount++
			} else {
				request.RemoteCount++
			}
		case portfoliosync.ActionCreate, portfoliosync.ActionUpdate, portfoliosync.ActionClose:
			if source == portfoliosync.SourceGitLab {
				request.RemoteCount++
			} else {
				request.LocalCount++
			}
		default:
			continue
		}
		appendUnique(&request.ItemIDs, seenItems, r.ID)
		appendUnique(&request.RowIDs, seenRows, r.ID)
	}
	sort.Strings(request.ItemIDs)
	sort.Strings(request.RowIDs)
	return request
}

func appendUnique(values *[]string, seen map[string]bool, value string) {
	if value == "" || seen[value] {
		return
	}
	seen[value] = true
	*values = append(*values, value)
}

func syncFailureRowIDs(request syncBatchRequest, err error) map[string]bool {
	failed := make(map[string]bool)
	if err == nil {
		return failed
	}
	message := err.Error()
	for _, id := range request.RowIDs {
		if id != "" && strings.Contains(message, id) {
			failed[id] = true
		}
	}
	// Errors raised before an item-specific operation (planning, collection
	// import, remote batch reads, etc.) cannot be attributed safely.
	if len(failed) == 0 {
		for _, id := range request.RowIDs {
			failed[id] = true
		}
	}
	return failed
}

// syncOutcomeStates maps the blocked and failed items of a sync result to the
// row states shown in the sync view. Rows absent from the map were synced.
func syncOutcomeStates(result portfoliosync.ApplyResult) map[string]syncExecutionState {
	states := make(map[string]syncExecutionState, len(result.BlockedItems)+len(result.FailedItems))
	for _, blocked := range result.BlockedItems {
		message := blocked.Reason
		if blocked.Hint != "" {
			message += " — " + blocked.Hint
		}
		states[blocked.ID] = syncExecutionState{Status: syncExecutionBlocked, Error: message}
	}
	for _, failed := range result.FailedItems {
		message := failed.Error
		if failed.Hint != "" {
			message += " — " + failed.Hint
		}
		states[failed.ID] = syncExecutionState{Status: syncExecutionFailed, Error: message}
	}
	return states
}

func (m *Model) toggleSyncSelection() {
	r, ok := m.selected()
	if !ok {
		return
	}
	if r.CollectionAction != "" {
		m.status = "Collection changes are included by the global sync (S)"
		return
	}
	if r.Action == portfoliosync.ActionBlocked {
		m.status = "Blocked: " + r.BlockedReason + " · Enter shows how to fix"
		return
	}
	if m.syncSelected == nil {
		m.syncSelected = map[string]bool{}
	}
	if m.syncSelected[r.ID] {
		delete(m.syncSelected, r.ID)
	} else {
		m.syncSelected[r.ID] = true
	}
	m.status = fmt.Sprintf("Selected %d sync item(s)", len(m.syncSelected))
}

func (m *Model) selectAllVisibleSyncRows() {
	if m.syncSelected == nil {
		m.syncSelected = map[string]bool{}
	}
	for _, r := range m.rows {
		if r.CollectionAction == "" && r.Action != portfoliosync.ActionBlocked && r.Action != portfoliosync.ActionNoop {
			m.syncSelected[r.ID] = true
		}
	}
	m.status = fmt.Sprintf("Selected %d visible sync item(s)", len(m.syncSelected))
}

func (m *Model) resolveSyncSelection(policy portfoliosync.ConflictPolicy) int {
	resolved := 0
	if len(m.syncSelected) == 0 {
		r, ok := m.selected()
		if ok && r.Action == portfoliosync.ActionConflict {
			m.resolutions[r.ID] = policy
			resolved = 1
		}
		return resolved
	}
	for _, r := range m.syncRows() {
		if m.syncSelected[r.ID] && r.Action == portfoliosync.ActionConflict {
			m.resolutions[r.ID] = policy
			resolved++
		}
	}
	return resolved
}

func (m *Model) forceSyncSelection(source portfoliosync.SyncSource) int {
	if m.sourceOverrides == nil {
		m.sourceOverrides = map[string]portfoliosync.SyncSource{}
	}
	forced := 0
	apply := func(r row) {
		if r.CollectionAction != "" || r.Action == portfoliosync.ActionNoop {
			return
		}
		m.sourceOverrides[r.ID] = source
		if source == portfoliosync.SourceGitLab {
			delete(m.dependencyResolutions, r.ID)
		}
		if m.syncSelected == nil {
			m.syncSelected = map[string]bool{}
		}
		m.syncSelected[r.ID] = true
		forced++
	}
	if len(m.syncSelected) == 0 {
		if r, ok := m.selected(); ok {
			apply(r)
		}
		return forced
	}
	for _, r := range m.syncRows() {
		if m.syncSelected[r.ID] {
			apply(r)
		}
	}
	return forced
}

func (m *Model) detachSelectedSyncDependency() bool {
	r, ok := m.selected()
	if !ok || r.Action != portfoliosync.ActionBlocked || (r.BlockedDependency != "parent" && r.BlockedDependency != "milestone") {
		return false
	}
	if m.dependencyResolutions == nil {
		m.dependencyResolutions = map[string]portfoliosync.DependencyResolution{}
	}
	resolution := m.dependencyResolutions[r.ID]
	choice := &portfoliosync.DependencyChoice{Action: portfoliosync.DependencyDetach}
	if r.BlockedDependency == "parent" {
		resolution.Parent = choice
	} else {
		resolution.Milestone = choice
	}
	m.dependencyResolutions[r.ID] = resolution
	if m.sourceOverrides == nil {
		m.sourceOverrides = map[string]portfoliosync.SyncSource{}
	}
	m.sourceOverrides[r.ID] = portfoliosync.SourceLocal
	if m.syncSelected == nil {
		m.syncSelected = map[string]bool{}
	}
	m.syncSelected[r.ID] = true
	m.status = fmt.Sprintf("%s will be detached from %s during sync", r.BlockedDependency, r.ID)
	return true
}

func (m *Model) beginSyncBatch(request syncBatchRequest) tea.Cmd {
	if m.syncExecution == nil {
		m.syncExecution = map[string]syncExecutionState{}
	}
	for _, id := range request.RowIDs {
		m.syncExecution[id] = syncExecutionState{Status: syncExecutionSyncing}
	}
	m.syncConfirm = nil
	m.busy = true
	m.err = nil
	m.syncProgress = nil
	m.status = fmt.Sprintf("Synchronizing %d ready item(s)…", request.readyCount())
	m.syncRun = newSyncRun(m.remote, request.IncludeCollections, time.Now())
	progress := make(chan portfoliosync.ProgressEvent, 16)
	return tea.Batch(m.syncApplyBatchCmd(request, progress), waitSyncProgress(m.syncRun, progress), syncTick(m.syncRun))
}

func waitSyncProgress(run *syncRun, updates <-chan portfoliosync.ProgressEvent) tea.Cmd {
	return func() tea.Msg {
		event, ok := <-updates
		if !ok {
			return syncProgressClosedMsg{}
		}
		return syncProgressMsg{run: run, event: event, updates: updates}
	}
}

func syncProgressStatus(event portfoliosync.ProgressEvent) string {
	const barWidth = 14
	phaseFraction := 0.0
	if event.Total > 0 {
		phaseFraction = float64(event.Current) / float64(event.Total)
	}
	overall := 0.0
	if event.PhaseCount > 0 {
		overall = (float64(max(0, event.PhaseIndex-1)) + phaseFraction) / float64(event.PhaseCount)
	}
	filled := min(barWidth, max(0, int(overall*barWidth)))
	bar := strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)
	count := ""
	if event.Total > 0 {
		count = fmt.Sprintf(" · %d/%d", event.Current, event.Total)
	}
	item := ""
	if event.ItemTitle != "" {
		item = " · " + event.ItemTitle
	}
	return fmt.Sprintf("%s %d/%d · %s%s%s", bar, event.PhaseIndex, event.PhaseCount, event.Message, count, item)
}

func (m *Model) beginSyncPlan() tea.Cmd { return m.startSyncPlan(false) }

func (m *Model) beginFullSyncPlan() tea.Cmd { return m.startSyncPlan(true) }

// startSyncPlan builds a plan and shows its steps in the progress dialog.
// The summary of a synchronization that is still on screen is kept: the
// plan then reports its steps in the status bar only.
func (m *Model) startSyncPlan(full bool) tea.Cmd {
	m.syncPlanGeneration++
	run := newSyncPlanRun(m.remote, time.Now())
	if m.syncRun != nil && m.syncRun.Kind == runApply && !m.syncRun.Hidden {
		run.Hidden = true
	} else {
		m.syncRun = run
	}
	progress := make(chan portfoliosync.ProgressEvent, 16)
	return tea.Batch(m.syncPlanCmd(m.syncPlanGeneration, full, progress), waitSyncProgress(run, progress), syncTick(run))
}

func (m *Model) removeAppliedSyncRows(ids []string) {
	remove := make(map[string]bool, len(ids))
	for _, id := range ids {
		remove[id] = true
		delete(m.syncExecution, id)
		delete(m.resolutions, id)
		delete(m.sourceOverrides, id)
		delete(m.dependencyResolutions, id)
		delete(m.syncSelected, id)
	}
	changes := m.syncChanges[:0]
	for _, change := range m.syncChanges {
		if !remove[change.ID] {
			changes = append(changes, change)
		}
	}
	m.syncChanges = changes
	collections := m.collectionChanges[:0]
	for _, change := range m.collectionChanges {
		if !remove[change.ID] {
			collections = append(collections, change)
		}
	}
	m.collectionChanges = collections
}

func (m *Model) pruneSyncSelection() {
	valid := make(map[string]bool, len(m.syncChanges))
	for _, r := range m.syncRows() {
		valid[r.ID] = true
	}
	for id := range m.syncSelected {
		if !valid[id] {
			delete(m.syncSelected, id)
		}
	}
	for id := range m.resolutions {
		if !valid[id] {
			delete(m.resolutions, id)
		}
	}
	for id := range m.sourceOverrides {
		if !valid[id] {
			delete(m.sourceOverrides, id)
		}
	}
	for id := range m.dependencyResolutions {
		if !valid[id] {
			delete(m.dependencyResolutions, id)
		}
	}
}

func (m Model) syncNothingReadyMessage(request syncBatchRequest) string {
	switch {
	case request.UnresolvedCount > 0 && request.BlockedCount > 0:
		return fmt.Sprintf("Nothing ready: %d conflict(s) need a source and %d item(s) are blocked", request.UnresolvedCount, request.BlockedCount)
	case request.UnresolvedCount > 0:
		return fmt.Sprintf("Nothing ready: choose a source for %d conflict(s) with l or r", request.UnresolvedCount)
	case request.BlockedCount > 0:
		return fmt.Sprintf("Nothing ready: %d item(s) are blocked", request.BlockedCount)
	default:
		return "No ready sync item selected"
	}
}

func (m Model) handleSyncConfirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.syncConfirm == nil {
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.syncConfirm = nil
		m.status = "Sync cancelled"
		return m, nil
	case "enter":
		request := *m.syncConfirm
		return m, m.beginSyncBatch(request)
	case "q", "ctrl+c":
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) renderSyncConfirmation(width, height int) string {
	if m.syncConfirm == nil {
		return ""
	}
	request := m.syncConfirm
	title := "Apply selected sync changes?"
	if request.Global {
		title = "Apply all ready sync changes?"
	}
	lines := []string{
		m.styles.Title.Render(title),
		strings.Repeat("─", max(4, min(width, 44))),
		"",
		fmt.Sprintf("Ready                  %d", request.readyCount()),
		m.styles.Push.Render(fmt.Sprintf("Local → GitLab         %d", request.LocalCount)),
		m.styles.Pull.Render(fmt.Sprintf("GitLab → local         %d", request.RemoteCount)),
	}
	if request.UnresolvedCount > 0 || request.BlockedCount > 0 {
		lines = append(lines, "", m.styles.Heading.Render("Skipped"))
		if request.UnresolvedCount > 0 {
			lines = append(lines, fmt.Sprintf("Choice required         %d", request.UnresolvedCount))
		}
		if request.BlockedCount > 0 {
			lines = append(lines, fmt.Sprintf("Blocked                 %d", request.BlockedCount))
		}
	}
	lines = append(lines, "", m.hints(width, "enter", "confirm", "esc", "cancel"))
	return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
}

func (m Model) renderSyncSummary(width int) string {
	ready, unresolved, blocked := 0, 0, 0
	for _, r := range m.syncRows() {
		if r.CollectionAction != "" {
			if r.CollectionAction == portfoliosync.CollectionBlocked {
				blocked++
			} else {
				ready++
			}
			continue
		}
		switch r.Action {
		case portfoliosync.ActionBlocked:
			blocked++
		case portfoliosync.ActionConflict:
			if m.resolutions[r.ID] == "" {
				unresolved++
			} else {
				ready++
			}
		case portfoliosync.ActionCreate, portfoliosync.ActionUpdate, portfoliosync.ActionPull, portfoliosync.ActionClose:
			ready++
		}
	}
	text := fmt.Sprintf("Ready %d · Choice required %d · Blocked %d · Selected %d", ready, unresolved, blocked, len(m.syncSelected))
	if m.busy {
		text += " · syncing"
	}
	return m.styles.Muted.Render(textutil.Truncate(text, width))
}

func (m Model) syncSelectionMark(r row) string {
	if m.page != PageSync || r.CollectionAction != "" || r.Action == portfoliosync.ActionBlocked {
		return ""
	}
	if m.syncSelected[r.ID] {
		return "[x] "
	}
	return "[ ] "
}

func (m Model) syncExecutionBadge(r row) string {
	state, ok := m.syncExecution[r.ID]
	if !ok {
		return ""
	}
	switch state.Status {
	case syncExecutionSyncing:
		return m.styles.Push.Render("◌ SYNCING")
	case syncExecutionSynced:
		return m.styles.Open.Render("✓ SYNCED")
	case syncExecutionFailed:
		return m.styles.Conflict.Render("✕ FAILED")
	case syncExecutionBlocked:
		return m.styles.Conflict.Render("⊘ BLOCKED")
	default:
		return ""
	}
}

func (m Model) syncPlanBadge(r row) string {
	if badge := m.syncExecutionBadge(r); badge != "" {
		return badge
	}
	if r.Action != portfoliosync.ActionBlocked {
		switch m.sourceOverrides[r.ID] {
		case portfoliosync.SourceLocal:
			return m.styles.Push.Render("↑ LOCAL")
		case portfoliosync.SourceGitLab:
			return m.styles.Pull.Render("↓ GITLAB")
		}
	}
	switch r.Action {
	case portfoliosync.ActionConflict:
		switch m.resolutions[r.ID] {
		case portfoliosync.ConflictLocal:
			return m.styles.Push.Render("↑ LOCAL")
		case portfoliosync.ConflictRemote:
			return m.styles.Pull.Render("↓ GITLAB")
		default:
			return m.styles.Conflict.Render("! CHOICE")
		}
	case portfoliosync.ActionPull:
		return m.styles.Pull.Render("↓ GITLAB")
	case portfoliosync.ActionCreate, portfoliosync.ActionUpdate, portfoliosync.ActionClose:
		return m.styles.Push.Render("↑ LOCAL")
	case portfoliosync.ActionBlocked:
		if m.sourceOverrides[r.ID] == portfoliosync.SourceGitLab {
			return m.styles.Pull.Render("↓ REPAIR")
		}
		if _, ok := m.dependencyResolutions[r.ID]; ok {
			return m.styles.Push.Render("↑ DETACH")
		}
		return m.styles.Conflict.Render("⚠ BLOCKED")
	default:
		return ""
	}
}

func (m Model) syncRows() []row {
	if len(m.syncChanges) == 0 && len(m.collectionChanges) == 0 {
		return nil
	}
	changes := append([]portfoliosync.Change(nil), m.syncChanges...)
	var out []row
	for _, c := range changes {
		if c.Action == portfoliosync.ActionNoop {
			continue
		}
		r := row{ID: c.ID, Kind: c.Kind, Title: c.Title, Action: c.Action, Fields: c.Fields, Diffs: c.Diffs, Local: c.Local, RemoteState: c.RemoteState, BlockedReason: c.BlockedReason, BlockedHint: c.BlockedHint, BlockedDependency: c.BlockedDependency, BlockedReference: c.BlockedReference}
		if item := m.findWorkItem(c.ID); item != nil {
			base := m.workItemRow(item, 0, false, false)
			r.Path, r.Description, r.State, r.Status, r.Weight = base.Path, base.Description, base.State, base.Status, base.Weight
			r.Project, r.Parent, r.Milestone, r.Template = base.Project, base.Parent, base.Milestone, base.Template
			r.Labels, r.Assignees, r.DependsOn = base.Labels, base.Assignees, base.DependsOn
			r.CreatedAt, r.UpdatedAt = base.CreatedAt, base.UpdatedAt
			r.RemoteRef, r.RemoteURL = base.RemoteRef, base.RemoteURL
		} else if milestone := m.findMilestone(c.ID); milestone != nil {
			base := milestoneRow(milestone, 0, false, false, m.remote)
			r.Path, r.Description, r.State, r.RemoteRef, r.RemoteURL = base.Path, base.Description, base.State, base.RemoteRef, base.RemoteURL
		}
		out = append(out, r)
	}
	for _, c := range m.collectionChanges {
		title := c.Member.Title
		if strings.TrimSpace(c.CollectionTitle) != "" {
			title = fmt.Sprintf("%s · %s", c.CollectionTitle, c.Member.Title)
		}
		action := portfoliosync.ActionPull
		if c.Action == portfoliosync.CollectionBlocked {
			action = portfoliosync.ActionBlocked
		}
		remoteRef := "#" + c.Member.IID
		if c.Member.Kind == domain.KindEpic {
			remoteRef = "&" + c.Member.IID
		}
		out = append(out, row{ID: c.ID, Kind: c.Member.Kind, Title: title, Action: action, Fields: []string{"collection", string(c.CollectionKind), string(c.Action)}, Project: c.Member.ProjectPath, Parent: c.Member.ParentID, RemoteRef: remoteRef, Description: c.Reason, BlockedReason: c.Reason, BlockedHint: c.BlockedHint, Synthetic: true, CollectionAction: c.Action, CollectionKind: c.CollectionKind, CollectionID: c.CollectionID})
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := syncRank(out[i].Action), syncRank(out[j].Action)
		if ri != rj {
			return ri < rj
		}
		return rowUpdatedBefore(out[i], out[j])
	})
	return out
}

func countNonNoop(changes []portfoliosync.Change) int {
	n := 0
	for _, c := range changes {
		if c.Action != portfoliosync.ActionNoop {
			n++
		}
	}
	return n
}

func syncRank(a portfoliosync.Action) int {
	switch a {
	case portfoliosync.ActionBlocked:
		return 0
	case portfoliosync.ActionConflict:
		return 1
	case portfoliosync.ActionPull:
		return 1
	case portfoliosync.ActionCreate:
		return 2
	case portfoliosync.ActionUpdate, portfoliosync.ActionClose:
		return 3
	default:
		return 4
	}
}

func syncBadge(s Styles, a portfoliosync.Action) string {
	switch a {
	case portfoliosync.ActionConflict:
		return s.Conflict.Render("! CONFLICT")
	case portfoliosync.ActionBlocked:
		return s.Conflict.Render("⚠ BLOCKED")
	case portfoliosync.ActionPull:
		return s.Pull.Render("↓ PULL")
	case portfoliosync.ActionCreate:
		return s.Push.Render("↑ CREATE")
	case portfoliosync.ActionUpdate:
		return s.Push.Render("↑ UPDATE")
	case portfoliosync.ActionClose:
		return s.Push.Render("↑ CLOSE")
	default:
		return s.Muted.Render("= SYNCED")
	}
}

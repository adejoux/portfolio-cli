package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

func workItemStates(item *domain.WorkItem, remote gitlabremote.WorkItem, index *PortfolioIndex) (ItemState, ItemState) {
	localParent := index.ItemTitle(item.Parent)
	remoteParent := index.RemoteItemTitle(remote.ParentID)
	localMilestone := index.MilestoneTitle(item.Milestone)
	remoteMilestone := strings.TrimSpace(remote.MilestoneTitle)
	if remoteMilestone == "" && remote.MilestoneID != "" {
		remoteMilestone = remote.MilestoneID
	}
	local := ItemState{
		Title: item.Title, Description: normalizeManagedDescription(item.Description), State: strings.ToLower(item.State), Status: item.Status, Weight: item.Weight, Project: item.Project,
		Parent: localParent, Milestone: localMilestone, Labels: sortedCopy(item.Labels), Assignees: sortedCopy(item.Assignees),
	}
	remoteState := ItemState{
		Title: remote.Title, Description: normalizeManagedDescription(remote.Description), State: strings.ToLower(remote.State), Status: remote.Status, Weight: remote.Weight, Project: remote.NamespacePath,
		Parent: remoteParent, Milestone: remoteMilestone, Labels: sortedCopy(remote.Labels), Assignees: sortedCopy(remote.Assignees),
	}
	return local, remoteState
}

func milestoneStates(localMilestone *domain.Milestone, remote gitlabremote.Milestone) (ItemState, ItemState) {
	local := ItemState{Title: localMilestone.Title, Description: normalizeManagedDescription(localMilestone.Description), State: strings.ToLower(localMilestone.State), StartDate: localMilestone.StartDate, DueDate: localMilestone.DueDate}
	remoteState := ItemState{Title: remote.Title, Description: normalizeManagedDescription(remote.Description), State: strings.ToLower(remote.State), StartDate: remote.StartDate, DueDate: remote.DueDate}
	return local, remoteState
}

// inSync reports whether a linked work item and its GitLab counterpart
// already hold the same synchronized data. Besides the compared fields, the
// parent must be the same GitLab item: parents are compared by title in
// diffs, and two epics can share a title.
func inSync(item *domain.WorkItem, remote gitlabremote.WorkItem, index *PortfolioIndex, remoteName string) bool {
	local, remoteState := workItemStates(item, remote, index)
	if len(DiffStates(local, remoteState, item.Kind)) > 0 {
		return false
	}
	localParentID := ""
	if parent := index.Item(item.Parent); parent != nil {
		localParentID = strings.TrimSpace(parent.Remotes[remoteName].ID)
	} else if strings.TrimSpace(item.Parent) != "" {
		return false
	}
	return localParentID == strings.TrimSpace(remote.ParentID)
}

// adoptedBaseline is the baseline recording item and remote as synchronized.
func adoptedBaseline(remoteName string, item *domain.WorkItem, remote gitlabremote.WorkItem) SnapshotItem {
	ref := item.Remotes[remoteName]
	return SnapshotItem{
		ID: item.ID, Kind: item.Kind, Title: item.Title, State: item.State,
		Checksum: Checksum(item), RemoteID: ref.ID, Reference: ref.Reference,
		RemoteUpdatedAt: remote.UpdatedAt, RemoteChecksum: RemoteWorkItemChecksum(remote),
	}
}

func DiffStates(local, remote ItemState, kind domain.Kind) []FieldDiff {
	var diffs []FieldDiff
	add := func(field, l, r string) {
		if l != r {
			diffs = append(diffs, FieldDiff{Field: field, Local: l, Remote: r})
		}
	}
	add("title", local.Title, remote.Title)
	add("state", local.State, remote.State)
	if kind == domain.KindIssue {
		add("status", local.Status, remote.Status)
	}
	if kind != domain.KindMilestone {
		add("weight", formatWeight(local.Weight), formatWeight(remote.Weight))
		add("parent", local.Parent, remote.Parent)
		add("milestone", local.Milestone, remote.Milestone)
		add("labels", strings.Join(local.Labels, ", "), strings.Join(remote.Labels, ", "))
		add("assignees", strings.Join(local.Assignees, ", "), strings.Join(remote.Assignees, ", "))
	} else {
		add("start_date", local.StartDate, remote.StartDate)
		add("due_date", local.DueDate, remote.DueDate)
	}
	add("description", local.Description, remote.Description)
	return diffs
}

func diffFieldNames(diffs []FieldDiff) []string {
	fields := make([]string, 0, len(diffs))
	for _, d := range diffs {
		fields = append(fields, d.Field)
	}
	return fields
}

func sortedCopy(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func findMilestoneByRef(milestones []*domain.Milestone, ref string) *domain.Milestone {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	for _, m := range milestones {
		if m.ID == ref || m.Slug == ref || strings.EqualFold(m.Title, ref) {
			return m
		}
	}
	return nil
}

func milestoneBlockReason(item *domain.WorkItem, milestones []*domain.Milestone, remoteName string) string {
	if strings.TrimSpace(item.Milestone) == "" {
		return ""
	}
	m := findMilestoneByRef(milestones, item.Milestone)
	if m == nil {
		return fmt.Sprintf("references unknown local milestone %q", item.Milestone)
	}
	ref, ok := m.Remotes[remoteName]
	if !ok || strings.TrimSpace(ref.ID) == "" {
		// A global apply can create it first. It is only a hard dependency for
		// per-item apply, which is checked by the applier.
		return ""
	}
	return ""
}

func parentBlockReason(item *domain.WorkItem, index *PortfolioIndex, remoteName string) string {
	if strings.TrimSpace(item.Parent) == "" {
		return ""
	}
	parent := index.Item(item.Parent)
	if parent == nil {
		return fmt.Sprintf("references unknown local parent %q", item.Parent)
	}
	_ = remoteName
	return ""
}

func RemoteWorkItemChecksum(item gitlabremote.WorkItem) string {
	labels := append([]string(nil), item.Labels...)
	assignees := append([]string(nil), item.Assignees...)
	sort.Strings(labels)
	sort.Strings(assignees)
	managed := struct {
		Title       string
		Description string
		State       string
		Status      string
		Weight      *int `json:",omitempty"`
		ParentID    string
		MilestoneID string
		Labels      []string
		Assignees   []string
	}{
		Title:       item.Title,
		Description: normalizeManagedDescription(item.Description),
		State:       strings.ToLower(item.State),
		Status:      item.Status,
		Weight:      item.Weight,
		ParentID:    item.ParentID,
		MilestoneID: item.MilestoneID,
		Labels:      labels,
		Assignees:   assignees,
	}
	b, _ := json.Marshal(managed)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func formatWeight(weight *int) string {
	if weight == nil {
		return ""
	}
	return strconv.Itoa(*weight)
}

func RemoteMilestoneChecksum(item gitlabremote.Milestone) string {
	managed := struct {
		Title, Description, State, StartDate, DueDate string
	}{item.Title, normalizeManagedDescription(item.Description), strings.ToLower(item.State), item.StartDate, item.DueDate}
	b, _ := json.Marshal(managed)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func remoteChanged(prev SnapshotItem, currentChecksum string, currentUpdatedAt time.Time) bool {
	if prev.RemoteChecksum != "" {
		return prev.RemoteChecksum != currentChecksum
	}
	if !prev.RemoteUpdatedAt.IsZero() && !currentUpdatedAt.IsZero() {
		return currentUpdatedAt.After(prev.RemoteUpdatedAt.Add(time.Second))
	}
	return false
}

func reconcileAction(item *domain.WorkItem, prev SnapshotItem, known bool, remote gitlabremote.WorkItem) Action {
	if !known {
		return ActionConflict
	}
	localChanged := prev.Checksum != Checksum(item)
	remoteHasChanged := remoteChanged(prev, RemoteWorkItemChecksum(remote), remote.UpdatedAt)
	switch {
	case localChanged && remoteHasChanged:
		return ActionConflict
	case remoteHasChanged:
		return ActionPull
	case localChanged:
		if item.State == "closed" && prev.State != "closed" {
			return ActionClose
		}
		return ActionUpdate
	default:
		return ActionNoop
	}
}

func remoteSummaryMayHaveChanged(previous SnapshotItem, summary gitlabremote.WorkItem) bool {
	if previous.RemoteUpdatedAt.IsZero() || summary.UpdatedAt.IsZero() {
		return true
	}
	return RemoteUpdatedAfter(summary.UpdatedAt, previous.RemoteUpdatedAt)
}

const remoteScanOverlap = 2 * time.Minute

type RemotePlanOptions struct {
	Full bool
	Now  func() time.Time
	// Progress, when set, receives the plan's steps: ProgressPrepare (local
	// comparison), ProgressSummaries (GitLab scan) and ProgressDetails
	// (changed item reads).
	Progress ProgressFunc
}

// Plan steps reported through RemotePlanOptions.Progress.
const planProgressPhaseCount = 3

func (o RemotePlanOptions) report(event ProgressEvent) {
	if o.Progress == nil {
		return
	}
	event.PhaseCount = planProgressPhaseCount
	switch event.Phase {
	case ProgressPrepare:
		event.PhaseIndex = 1
	case ProgressSummaries:
		event.PhaseIndex = 2
	case ProgressDetails:
		event.PhaseIndex = 3
	}
	o.Progress(event)
}

// batchProgressContext reports the progress of batched GitLab reads made
// under the returned context as events of phase.
func (o RemotePlanOptions) batchProgressContext(ctx context.Context, phase ProgressPhase, message string) context.Context {
	if o.Progress == nil {
		return ctx
	}
	return gitlabremote.WithBatchProgress(ctx, func(done, total int) {
		o.report(ProgressEvent{Phase: phase, Current: done, Total: total, Message: message})
	})
}

func (o RemotePlanOptions) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
}

// remoteFullVerificationDue reports whether a plan must read a summary of
// every linked item: on the first scan, when asked, or once interval has
// passed since the last full scan. The incremental feed cannot see items
// deleted in GitLab or moved out of the group, so the periodic full scan
// bounds how long such a change can go unnoticed.
func remoteFullVerificationDue(snapshot Snapshot, now time.Time, forced bool, interval time.Duration) bool {
	return forced || snapshot.RemoteScanAt.IsZero() || snapshot.RemoteFullScanAt.IsZero() || now.Sub(snapshot.RemoteFullScanAt) >= interval
}

// remoteScan is what a cheap scan learned about linked GitLab work items.
type remoteScan struct {
	// full reports that every verified (not dormant) item was read, so such
	// an item missing from summaries is gone or inaccessible. Otherwise
	// summaries holds only the items updated since the last scan.
	full      bool
	summaries map[string]gitlabremote.WorkItem
}

// scanRemoteChanges finds which linked work items may have changed in GitLab.
// A full scan reads a summary of every verified item; an incremental one
// reads the group's updatedAt-ordered feed since the last scan, falling back
// to a full scan on GitLab versions without that feed. Dormant items are only
// watched through the feed, also during a full scan.
func scanRemoteChanges(ctx context.Context, client *gitlabremote.Client, groupPath string, verify, dormant []string, snapshot Snapshot, full bool) (remoteScan, error) {
	if !full {
		updated, err := client.UpdatedGroupWorkItemsSince(ctx, groupPath, snapshot.RemoteScanAt.Add(-remoteScanOverlap))
		if err == nil {
			return remoteScan{summaries: feedSummaries(updated, verify, dormant)}, nil
		}
		// Compatibility fallback for GitLab installations whose schema does
		// not expose UPDATED_DESC yet. Correctness wins over performance.
		summaries, fullErr := client.GetManySummary(ctx, append(append([]string{}, verify...), dormant...))
		if fullErr != nil {
			return remoteScan{}, fmt.Errorf("incremental discovery: %v; summary fallback: %w", err, fullErr)
		}
		return remoteScan{full: true, summaries: summaries}, nil
	}
	summaries, err := client.GetManySummary(ctx, verify)
	if err != nil {
		return remoteScan{}, fmt.Errorf("summary batch: %w", err)
	}
	if len(dormant) > 0 {
		watched, err := watchDormant(ctx, client, groupPath, dormant, snapshot)
		if err != nil {
			return remoteScan{}, err
		}
		for id, summary := range watched {
			summaries[id] = summary
		}
	}
	return remoteScan{full: true, summaries: summaries}, nil
}

// watchDormant returns the dormant items GitLab changed since the last scan.
// Without a previous scan or the feed, it reads them all instead.
func watchDormant(ctx context.Context, client *gitlabremote.Client, groupPath string, dormant []string, snapshot Snapshot) (map[string]gitlabremote.WorkItem, error) {
	if !snapshot.RemoteScanAt.IsZero() {
		updated, err := client.UpdatedGroupWorkItemsSince(ctx, groupPath, snapshot.RemoteScanAt.Add(-remoteScanOverlap))
		if err == nil {
			return feedSummaries(updated, nil, dormant), nil
		}
	}
	summaries, err := client.GetManySummary(ctx, dormant)
	if err != nil {
		return nil, fmt.Errorf("dormant summary batch: %w", err)
	}
	return summaries, nil
}

func feedSummaries(updated []gitlabremote.RecentWorkItem, idSets ...[]string) map[string]gitlabremote.WorkItem {
	linked := map[string]bool{}
	for _, ids := range idSets {
		for _, id := range ids {
			linked[id] = true
		}
	}
	summaries := map[string]gitlabremote.WorkItem{}
	for _, recent := range updated {
		if linked[recent.ID] {
			summaries[recent.ID] = workItemSummaryFromRecent(recent)
		}
	}
	return summaries
}

func workItemSummaryFromRecent(item gitlabremote.RecentWorkItem) gitlabremote.WorkItem {
	kind := domain.KindIssue
	if strings.EqualFold(strings.TrimSpace(item.Type), "epic") {
		kind = domain.KindEpic
	}
	return gitlabremote.WorkItem{
		ID: item.ID, IID: item.IID, Kind: kind, Title: item.Title,
		State: item.State, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
		WebURL: item.WebURL, NamespacePath: item.NamespacePath,
	}
}

// RemotePlan compares the last synchronization baseline with both the local
// Markdown state and the current GitLab state.
func RemotePlan(ctx context.Context, cfg config.Config, remoteName string, items []*domain.WorkItem, store *Store, debug bool, debugOut io.Writer) (Plan, error) {
	return RemotePlanWithOptions(ctx, cfg, remoteName, items, store, debug, debugOut, RemotePlanOptions{})
}

// RemotePlanWithOptions builds an incremental plan by default. A cheap
// updatedAt-ordered group feed discovers remote candidates since the last
// successful scan; full summary verification is reserved for the first run,
// an explicit request, or the remote's full_verification_interval.
func RemotePlanWithOptions(ctx context.Context, cfg config.Config, remoteName string, items []*domain.WorkItem, store *Store, debug bool, debugOut io.Writer, opts RemotePlanOptions) (Plan, error) {
	opts.report(ProgressEvent{Phase: ProgressPrepare, Total: len(items), Message: "Comparing local files with the last sync"})
	localPlan, err := NewPlanner(store).Plan(remoteName, items)
	if err != nil {
		return Plan{}, err
	}
	remoteCfg, ok := cfg.Remotes[remoteName]
	if !ok {
		return Plan{}, fmt.Errorf("remote %q is not configured", remoteName)
	}
	interval, err := remoteCfg.FullVerificationEvery()
	if err != nil {
		return Plan{}, fmt.Errorf("remote %q: %w", remoteName, err)
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return Plan{}, err
	}
	client.SetGraphQLDebug(debug, debugOut)

	snapshot, err := store.Load(remoteName)
	if err != nil {
		return Plan{}, err
	}
	milestones, err := markdown.NewMilestoneRepository(cfg).List()
	if err != nil {
		return Plan{}, err
	}
	index := NewPortfolioIndex(items, milestones, nil, remoteName)
	scanStartedAt := opts.now()
	fullVerification := remoteFullVerificationDue(snapshot, scanStartedAt, opts.Full, interval)
	localPlan.FullVerification = fullVerification
	localPlan.ScanStartedAt = scanStartedAt

	// A forced full verification (R) reads dormant items too, so it still
	// finds those deleted in GitLab.
	dormancy := Dormancy{}
	if !opts.Full {
		if dormancy, err = NewDormancy(cfg, scanStartedAt); err != nil {
			return Plan{}, fmt.Errorf("sync.dormant_after: %w", err)
		}
	}
	dormant := dormancy.WorkItems(items, remoteName, snapshot)
	localPlan.Dormant = len(dormant)

	remoteIDs := make([]string, 0, len(items))
	var dormantRemoteIDs []string
	localIDByRemoteID := make(map[string]string, len(items))
	for _, item := range items {
		if ref, ok := item.Remotes[remoteName]; ok && strings.TrimSpace(ref.ID) != "" {
			if dormant[item.ID] {
				dormantRemoteIDs = append(dormantRemoteIDs, ref.ID)
			} else {
				remoteIDs = append(remoteIDs, ref.ID)
			}
			localIDByRemoteID[ref.ID] = item.ID
		}
	}

	localChanges := 0
	for _, change := range localPlan.Changes {
		if change.Action != ActionNoop {
			localChanges++
		}
	}
	opts.report(ProgressEvent{Phase: ProgressPrepare, Current: len(items), Total: len(items), Message: fmt.Sprintf("%d %s, %d changed locally", len(items), plural(len(items), "item"), localChanges)})

	scanMessage := "Reading GitLab updates since the last scan"
	if fullVerification {
		scanMessage = "Verifying every linked GitLab item"
	}
	opts.report(ProgressEvent{Phase: ProgressSummaries, Total: len(remoteIDs), Message: scanMessage, Indeterminate: !fullVerification})
	scan, err := scanRemoteChanges(opts.batchProgressContext(ctx, ProgressSummaries, scanMessage), client, remoteCfg.GroupPath, remoteIDs, dormantRemoteIDs, snapshot, fullVerification)
	if err != nil {
		return Plan{}, err
	}
	localPlan.FullVerification = scan.full
	remoteCandidates := map[string]bool{}
	missingRemote := make(map[string]bool)
	for remoteID, localID := range localIDByRemoteID {
		summary, seen := scan.summaries[remoteID]
		if !seen {
			if scan.full && !dormant[localID] {
				missingRemote[localID] = true
			}
			continue
		}
		previous, known := snapshot.Items[localID]
		if !known || remoteSummaryMayHaveChanged(previous, summary) {
			remoteCandidates[localID] = true
		}
	}
	for remoteID := range snapshot.PendingRemoteChanges {
		if localID, linked := localIDByRemoteID[remoteID]; linked {
			remoteCandidates[localID] = true
		}
	}
	localPlan.RemoteCandidates = len(remoteCandidates)
	scanDone := fmt.Sprintf("%d changed in GitLab", len(remoteCandidates))
	if scan.full {
		scanDone = fmt.Sprintf("%d linked, %d changed in GitLab", len(remoteIDs), len(remoteCandidates))
	}
	if len(dormant) > 0 {
		scanDone += fmt.Sprintf(", %d dormant", len(dormant))
	}
	opts.report(ProgressEvent{Phase: ProgressSummaries, Current: len(remoteIDs), Total: len(remoteIDs), Message: scanDone})

	needsDetails := make(map[string]bool)
	detailIDs := make([]string, 0)
	for _, change := range localPlan.Changes {
		item := index.Item(change.ID)
		if item == nil {
			continue
		}
		ref, linked := item.Remotes[remoteName]
		if !linked || strings.TrimSpace(ref.ID) == "" {
			continue
		}
		if missingRemote[item.ID] {
			continue
		}
		prev, known := snapshot.Items[item.ID]
		localChanged := !known || prev.Checksum != Checksum(item)
		if localChanged || remoteCandidates[item.ID] {
			needsDetails[item.ID] = true
			detailIDs = append(detailIDs, ref.ID)
		}
	}

	// Phase 2: expensive widgets only for candidate changes/conflicts.
	const detailMessage = "Reading changed items"
	opts.report(ProgressEvent{Phase: ProgressDetails, Total: len(detailIDs), Message: detailMessage})
	details, err := client.GetManyDetails(opts.batchProgressContext(ctx, ProgressDetails, detailMessage), detailIDs)
	if err != nil {
		return Plan{}, fmt.Errorf("detail batch: %w", err)
	}
	opts.report(ProgressEvent{Phase: ProgressDetails, Current: len(detailIDs), Total: len(detailIDs), Message: fmt.Sprintf("%d %s read", len(detailIDs), plural(len(detailIDs), "item"))})
	if err := cacheRemoteUsers(store.root, remoteName, details); err != nil {
		return Plan{}, fmt.Errorf("cache GitLab assignees: %w", err)
	}

	// keepRemoteCandidate remembers a GitLab change the plan does not settle
	// (the item is blocked), so the next incremental plan still reads it:
	// the scan cursor moves past it below.
	keepRemoteCandidate := func(item *domain.WorkItem) {
		ref, linked := item.Remotes[remoteName]
		if !linked || !remoteCandidates[item.ID] {
			return
		}
		if summary, seen := scan.summaries[ref.ID]; seen {
			snapshot.PendingRemoteChanges[ref.ID] = summary.UpdatedAt
		}
	}
	for i := range localPlan.Changes {
		c := &localPlan.Changes[i]
		item := index.Item(c.ID)
		if item == nil {
			continue
		}
		if reason := parentBlockReason(item, index, remoteName); reason != "" {
			keepRemoteCandidate(item)
			c.Action = ActionBlocked
			c.BlockedReason = reason
			c.BlockedHint = "Take GitLab to import the remote parent, choose an existing local parent, or detach the stale parent reference."
			c.BlockedDependency = "parent"
			c.BlockedReference = item.Parent
			c.Fields = []string{"parent"}
			localState := ItemState{
				Title: item.Title, Description: normalizeManagedDescription(item.Description),
				State: strings.ToLower(item.State), Status: item.Status, Project: item.Project,
				Parent: item.Parent, Milestone: item.Milestone,
				Labels: sortedCopy(item.Labels), Assignees: sortedCopy(item.Assignees),
			}
			c.Local = &localState
			continue
		}
		if reason := milestoneBlockReason(item, milestones, remoteName); reason != "" {
			keepRemoteCandidate(item)
			c.Action = ActionBlocked
			c.BlockedReason = reason
			c.BlockedHint = fmt.Sprintf("Choose an existing milestone, import or create %q locally, or remove the milestone reference from the item.", item.Milestone)
			c.BlockedDependency = "milestone"
			c.BlockedReference = item.Milestone
			c.Fields = []string{"milestone"}
			localState := ItemState{
				Title: item.Title, Description: normalizeManagedDescription(item.Description),
				State: strings.ToLower(item.State), Status: item.Status, Project: item.Project,
				Parent: index.ItemTitle(item.Parent), Milestone: item.Milestone,
				Labels: sortedCopy(item.Labels), Assignees: sortedCopy(item.Assignees),
			}
			c.Local = &localState
			continue
		}

		ref, linked := item.Remotes[remoteName]
		if !linked || strings.TrimSpace(ref.ID) == "" {
			continue
		}
		if missingRemote[item.ID] {
			c.Action = ActionBlocked
			c.Fields = []string{FieldRemoteMissing}
			c.BlockedReason = "GitLab work item is no longer returned; it may have been deleted, moved, or become inaccessible"
			c.BlockedHint = "Check access to the item and its GitLab ID. If it was deleted, remove the stale remote mapping; if it moved, re-import it from the new project."
			continue
		}

		if !needsDetails[item.ID] {
			c.Action = ActionNoop
			c.Fields = nil
			c.Diffs = nil
			continue
		}

		remoteItem, ok := details[ref.ID]
		if !ok {
			return Plan{}, fmt.Errorf("plan remote %s %s: GitLab work item %s was not returned by detail batch", item.Kind, item.ID, ref.ID)
		}
		prev, known := snapshot.Items[item.ID]
		localState, remoteState := workItemStates(item, remoteItem, index)
		c.Local = &localState
		c.RemoteState = &remoteState
		c.Diffs = DiffStates(localState, remoteState, item.Kind)
		if inSync(item, remoteItem, index, remoteName) {
			// Both sides already match: no conflict and nothing to do, even
			// without a baseline (after a recursive import) or with a stale one
			// (a baseline that was not saved before an interrupted sync).
			c.Action = ActionNoop
			c.Fields = nil
			c.Diffs = nil
			snapshot.Items[item.ID] = adoptedBaseline(remoteName, item, remoteItem)
			delete(snapshot.PendingRemoteChanges, ref.ID)
			continue
		}
		c.Action = reconcileAction(item, prev, known, remoteItem)
		switch c.Action {
		case ActionPull, ActionConflict, ActionUpdate, ActionClose:
			c.Fields = diffFieldNames(c.Diffs)
		case ActionNoop:
			c.Fields = nil
		}

		remoteHasChanged := !known || remoteChanged(prev, RemoteWorkItemChecksum(remoteItem), remoteItem.UpdatedAt)
		if remoteHasChanged && (c.Action == ActionPull || c.Action == ActionConflict) {
			snapshot.PendingRemoteChanges[ref.ID] = remoteItem.UpdatedAt
		} else if known {
			// updatedAt can advance for comments or other unmanaged GitLab data.
			// Advancing only the remote half of the baseline prevents repeatedly
			// loading full widgets while preserving any unsynchronized local edit.
			prev.RemoteUpdatedAt = remoteItem.UpdatedAt
			prev.RemoteChecksum = RemoteWorkItemChecksum(remoteItem)
			snapshot.Items[item.ID] = prev
			delete(snapshot.PendingRemoteChanges, ref.ID)
		}
	}

	snapshot.Remote = remoteName
	snapshot.RemoteScanAt = scanStartedAt
	if err := store.Save(snapshot); err != nil {
		return Plan{}, fmt.Errorf("save incremental sync cursor: %w", err)
	}
	localPlan.Offline = false
	return localPlan, nil
}

func RemoteMilestonePlan(ctx context.Context, cfg config.Config, remoteName string, milestones []*domain.Milestone, store *Store, debug bool, debugOut io.Writer) ([]Change, error) {
	return RemoteMilestonePlanWithOptions(ctx, cfg, remoteName, milestones, store, debug, debugOut, true)
}

// RemoteMilestonePlanWithOptions lists group milestones on every plan so a
// remote deletion is detected even during an incremental synchronization. Full
// details are still reconciled only for locally changed milestones or during a
// full verification.
func RemoteMilestonePlanWithOptions(ctx context.Context, cfg config.Config, remoteName string, milestones []*domain.Milestone, store *Store, debug bool, debugOut io.Writer, fullVerification bool) ([]Change, error) {
	snapshot, err := store.Load(remoteName)
	if err != nil {
		return nil, err
	}
	changes := PlanMilestones(remoteName, milestones, snapshot)
	remoteCfg, ok := cfg.Remotes[remoteName]
	if !ok {
		return nil, fmt.Errorf("remote %q is not configured", remoteName)
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return nil, err
	}
	client.SetGraphQLDebug(debug, debugOut)
	needsRemoteList := false
	for _, milestone := range milestones {
		if ref, linked := milestone.Remotes[remoteName]; linked && ref.ID != "" {
			needsRemoteList = true
			break
		}
	}
	remoteByID := map[string]gitlabremote.Milestone{}
	if needsRemoteList {
		remoteMilestones, err := client.ListGroupMilestones(ctx, remoteCfg.GroupPath)
		if err != nil {
			return nil, fmt.Errorf("list group milestones: %w", err)
		}
		for _, milestone := range remoteMilestones {
			remoteByID[strconv.Itoa(milestone.ID)] = milestone
		}
	}
	index := NewPortfolioIndex(nil, milestones, nil, remoteName)
	for i := range changes {
		c := &changes[i]
		m := index.Milestone(c.ID)
		if m == nil {
			continue
		}
		ref, linked := m.Remotes[remoteName]
		if !linked || ref.ID == "" {
			continue
		}
		prev, known := snapshot.Items[m.ID]
		localChanged := !known || prev.Checksum != ChecksumMilestone(m)
		rm, exists := remoteByID[ref.ID]
		if !exists {
			localState, _ := milestoneStates(m, gitlabremote.Milestone{})
			c.Local = &localState
			c.RemoteState = nil
			c.Fields = []string{"remote deletion"}
			if known && !localChanged {
				c.Action = ActionPull
				c.BlockedReason = "milestone was deleted on GitLab; the deletion will be accepted locally"
			} else {
				c.Action = ActionConflict
				c.BlockedReason = "milestone was deleted on GitLab after local changes; choose local to recreate it or remote to accept the deletion"
			}
			continue
		}
		if !fullVerification && !localChanged {
			c.Action = ActionNoop
			c.Fields = nil
			continue
		}
		localState, remoteState := milestoneStates(m, rm)
		c.Local = &localState
		c.RemoteState = &remoteState
		c.Diffs = DiffStates(localState, remoteState, domain.KindMilestone)
		if !known {
			c.Action = ActionConflict
			c.Fields = diffFieldNames(c.Diffs)
			if len(c.Fields) == 0 {
				c.Fields = []string{"sync baseline"}
			}
			continue
		}
		localChanged = prev.Checksum != ChecksumMilestone(m)
		updatedAt, _ := time.Parse(time.RFC3339, rm.UpdatedAt)
		remoteHasChanged := remoteChanged(prev, RemoteMilestoneChecksum(rm), updatedAt)
		switch {
		case localChanged && remoteHasChanged:
			c.Action = ActionConflict
			c.Fields = diffFieldNames(c.Diffs)
		case remoteHasChanged:
			c.Action = ActionPull
			c.Fields = diffFieldNames(c.Diffs)
		case localChanged:
			if m.State == "closed" && prev.State != "closed" {
				c.Action = ActionClose
			} else {
				c.Action = ActionUpdate
			}
			c.Fields = diffFieldNames(c.Diffs)
		default:
			c.Action = ActionNoop
			c.Fields = nil
		}
	}
	return changes, nil
}

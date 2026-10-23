package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

func TestResolveSyncSelectionAppliesOneSourceToEverySelectedConflict(t *testing.T) {
	m := Model{
		page: PageSync,
		syncChanges: []portfoliosync.Change{
			{ID: "issue-1", Kind: domain.KindIssue, Action: portfoliosync.ActionConflict},
			{ID: "issue-2", Kind: domain.KindIssue, Action: portfoliosync.ActionConflict},
			{ID: "issue-3", Kind: domain.KindIssue, Action: portfoliosync.ActionUpdate},
		},
		syncSelected: map[string]bool{"issue-1": true, "issue-2": true, "issue-3": true},
		resolutions:  map[string]portfoliosync.ConflictPolicy{},
	}

	if got := m.resolveSyncSelection(portfoliosync.ConflictRemote); got != 2 {
		t.Fatalf("resolved %d conflicts, want 2", got)
	}
	for _, id := range []string{"issue-1", "issue-2"} {
		if got := m.resolutions[id]; got != portfoliosync.ConflictRemote {
			t.Fatalf("resolution for %s = %q, want %q", id, got, portfoliosync.ConflictRemote)
		}
	}
	if _, ok := m.resolutions["issue-3"]; ok {
		t.Fatal("non-conflicting item received a conflict resolution")
	}
}

func TestBuildGlobalSyncBatchIncludesReadyAndSkipsUndeterminedItems(t *testing.T) {
	m := Model{
		page: PageSync,
		syncChanges: []portfoliosync.Change{
			{ID: "local", Kind: domain.KindIssue, Action: portfoliosync.ActionUpdate},
			{ID: "remote", Kind: domain.KindIssue, Action: portfoliosync.ActionPull},
			{ID: "resolved", Kind: domain.KindIssue, Action: portfoliosync.ActionConflict},
			{ID: "unresolved", Kind: domain.KindIssue, Action: portfoliosync.ActionConflict},
			{ID: "blocked", Kind: domain.KindIssue, Action: portfoliosync.ActionBlocked},
		},
		collectionChanges: []portfoliosync.CollectionChange{
			{ID: "collection:1", Action: portfoliosync.CollectionImport, CollectionKind: portfoliosync.CollectionProject, Member: portfoliosync.CollectionMember{Kind: domain.KindIssue}},
			{ID: "collection:blocked", Action: portfoliosync.CollectionBlocked, CollectionKind: portfoliosync.CollectionEpic, Member: portfoliosync.CollectionMember{Kind: domain.KindIssue}},
		},
		resolutions: map[string]portfoliosync.ConflictPolicy{"resolved": portfoliosync.ConflictLocal},
	}

	request := m.buildSyncBatch(true)
	if got, want := request.readyCount(), 4; got != want {
		t.Fatalf("ready count = %d, want %d", got, want)
	}
	if got, want := len(request.ItemIDs), 3; got != want {
		t.Fatalf("item ID count = %d, want %d (%v)", got, want, request.ItemIDs)
	}
	if !request.IncludeCollections {
		t.Fatal("global batch should include collection changes")
	}
	if request.LocalCount != 2 || request.RemoteCount != 2 {
		t.Fatalf("directions = local:%d remote:%d, want local:2 remote:2", request.LocalCount, request.RemoteCount)
	}
	if request.UnresolvedCount != 1 || request.BlockedCount != 2 {
		t.Fatalf("skipped = unresolved:%d blocked:%d, want 1 and 2", request.UnresolvedCount, request.BlockedCount)
	}
	if strings.Contains(strings.Join(request.RowIDs, ","), "unresolved") || strings.Contains(strings.Join(request.RowIDs, ","), "blocked") {
		t.Fatalf("batch contains a non-ready item: %v", request.RowIDs)
	}
}

func TestBlockedDependencyBecomesReadyWithGitLabRepair(t *testing.T) {
	m := Model{
		page: PageSync,
		syncChanges: []portfoliosync.Change{{
			ID: "issue-1", Kind: domain.KindIssue, Action: portfoliosync.ActionBlocked,
			BlockedDependency: "parent", BlockedReference: "deleted-parent",
		}},
		syncSelected:    map[string]bool{"issue-1": true},
		sourceOverrides: map[string]portfoliosync.SyncSource{"issue-1": portfoliosync.SourceGitLab},
	}
	request := m.buildSyncBatch(false)
	if request.readyCount() != 1 || request.RemoteCount != 1 || request.BlockedCount != 0 {
		t.Fatalf("request=%#v, want one GitLab repair", request)
	}
}

func TestBlockedDependencyBecomesReadyWithDetach(t *testing.T) {
	m := Model{
		page: PageSync,
		syncChanges: []portfoliosync.Change{{
			ID: "issue-1", Kind: domain.KindIssue, Action: portfoliosync.ActionBlocked,
			BlockedDependency: "milestone", BlockedReference: "deleted-milestone",
		}},
		syncSelected: map[string]bool{"issue-1": true},
		dependencyResolutions: map[string]portfoliosync.DependencyResolution{
			"issue-1": {Milestone: &portfoliosync.DependencyChoice{Action: portfoliosync.DependencyDetach}},
		},
	}
	request := m.buildSyncBatch(false)
	if request.readyCount() != 1 || request.LocalCount != 1 || request.BlockedCount != 0 {
		t.Fatalf("request=%#v, want one detach repair", request)
	}
}

func TestBeginSyncBatchMarksRowsBeforeCommandCompletes(t *testing.T) {
	m := Model{syncExecution: map[string]syncExecutionState{}}
	request := syncBatchRequest{ItemIDs: []string{"issue-1", "issue-2"}, RowIDs: []string{"issue-1", "issue-2"}}

	cmd := m.beginSyncBatch(request)
	if cmd == nil {
		t.Fatal("beginSyncBatch returned no command")
	}
	if !m.busy {
		t.Fatal("model should be busy while the batch runs")
	}
	for _, id := range request.RowIDs {
		if got := m.syncExecution[id].Status; got != syncExecutionSyncing {
			t.Fatalf("execution status for %s = %q, want %q", id, got, syncExecutionSyncing)
		}
	}
}

func TestSyncProgressStatusIncludesPhaseCountAndCurrentItem(t *testing.T) {
	status := syncProgressStatus(portfoliosync.ProgressEvent{
		Phase: portfoliosync.ProgressItems, PhaseIndex: 5, PhaseCount: 6,
		Current: 2, Total: 4, ItemTitle: "Upgrade API", Message: "Synchronizing issue",
	})
	for _, want := range []string{"5/6", "2/4", "Synchronizing issue", "Upgrade API"} {
		if !strings.Contains(status, want) {
			t.Fatalf("status %q does not contain %q", status, want)
		}
	}
}

func TestFailedSyncMarksOnlyItemNamedByError(t *testing.T) {
	m := Model{
		busy: true,
		syncExecution: map[string]syncExecutionState{
			"issue-1": {Status: syncExecutionSyncing},
			"issue-2": {Status: syncExecutionSyncing},
			"issue-3": {Status: syncExecutionSyncing},
		},
	}
	request := syncBatchRequest{
		ItemIDs: []string{"issue-1", "issue-2", "issue-3"},
		RowIDs:  []string{"issue-1", "issue-2", "issue-3"},
	}

	updated, _ := m.Update(syncApplyMsg{
		request: request,
		err:     errors.New("update issue issue-2: mutation failed"),
	})
	got := updated.(Model)
	if state := got.syncExecution["issue-2"]; state.Status != syncExecutionFailed {
		t.Fatalf("issue-2 status=%q, want failed", state.Status)
	}
	for _, id := range []string{"issue-1", "issue-3"} {
		if _, ok := got.syncExecution[id]; ok {
			t.Fatalf("%s inherited another item's failure", id)
		}
	}
	if !strings.Contains(got.status, "1 item") {
		t.Fatalf("status=%q", got.status)
	}
}

func TestGlobalSyncFailureStillMarksWholeBatch(t *testing.T) {
	request := syncBatchRequest{RowIDs: []string{"issue-1", "issue-2"}}
	failed := syncFailureRowIDs(request, errors.New("summary batch: connection reset"))
	if len(failed) != 2 || !failed["issue-1"] || !failed["issue-2"] {
		t.Fatalf("failed rows=%v", failed)
	}
}

func TestSuccessfulSyncKeepsResultVisibleAndSchedulesLocalRefreshOnly(t *testing.T) {
	m := Model{
		busy:          true,
		diffView:      true,
		syncSelected:  map[string]bool{"issue-1": true},
		syncExecution: map[string]syncExecutionState{"issue-1": {Status: syncExecutionSyncing}},
		resolutions:   map[string]portfoliosync.ConflictPolicy{"issue-1": portfoliosync.ConflictLocal},
	}
	request := syncBatchRequest{ItemIDs: []string{"issue-1"}, RowIDs: []string{"issue-1"}}

	updated, cmd := m.Update(syncApplyMsg{request: request})
	got := updated.(Model)
	if cmd == nil {
		t.Fatal("successful sync should schedule a local reload")
	}
	if got.syncReplanAfterLoad {
		t.Fatal("a successful targeted sync must not schedule a global remote replan")
	}
	if len(got.syncAppliedAfterLoad) != 1 || got.syncAppliedAfterLoad[0] != "issue-1" {
		t.Fatalf("applied rows=%v, want issue-1", got.syncAppliedAfterLoad)
	}
	if state := got.syncExecution["issue-1"].Status; state != syncExecutionSynced {
		t.Fatalf("execution status = %q, want %q", state, syncExecutionSynced)
	}
	if got.syncSelected["issue-1"] || got.resolutions["issue-1"] != "" {
		t.Fatal("applied row should be removed from selection and conflict overrides")
	}
	if got.diffView {
		t.Fatal("diff view should close after applying")
	}
}

func TestRemoveAppliedSyncRowsPreservesUnrelatedPlanEntries(t *testing.T) {
	m := Model{
		syncChanges: []portfoliosync.Change{
			{ID: "issue-1", Action: portfoliosync.ActionUpdate},
			{ID: "issue-2", Action: portfoliosync.ActionPull},
		},
		collectionChanges: []portfoliosync.CollectionChange{
			{ID: "collection-1", Action: portfoliosync.CollectionImport},
		},
		syncSelected:  map[string]bool{"issue-1": true, "issue-2": true},
		resolutions:   map[string]portfoliosync.ConflictPolicy{},
		syncExecution: map[string]syncExecutionState{"issue-1": {Status: syncExecutionSynced}},
	}

	m.removeAppliedSyncRows([]string{"issue-1", "collection-1"})
	if len(m.syncChanges) != 1 || m.syncChanges[0].ID != "issue-2" {
		t.Fatalf("work item changes=%#v, want only issue-2", m.syncChanges)
	}
	if len(m.collectionChanges) != 0 {
		t.Fatalf("collection changes=%#v, want none", m.collectionChanges)
	}
	if m.syncSelected["issue-1"] || !m.syncSelected["issue-2"] {
		t.Fatalf("selection=%v", m.syncSelected)
	}
}

func TestStaleSyncPlanIsIgnored(t *testing.T) {
	m := Model{
		busy:               true,
		syncPlanGeneration: 2,
		syncChanges:        []portfoliosync.Change{{ID: "current", Action: portfoliosync.ActionUpdate}},
	}

	updated, _ := m.Update(syncPlanMsg{
		generation: 1,
		changes:    []portfoliosync.Change{{ID: "stale", Action: portfoliosync.ActionPull}},
	})
	got := updated.(Model)
	if len(got.syncChanges) != 1 || got.syncChanges[0].ID != "current" {
		t.Fatalf("stale plan replaced current changes: %#v", got.syncChanges)
	}
	if !got.busy {
		t.Fatal("ignoring an old plan must not end the current operation")
	}
}

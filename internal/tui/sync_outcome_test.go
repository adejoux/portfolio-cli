package tui

import (
	"errors"
	"strings"
	"testing"

	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

func TestSyncOutcomeStatesMarksBlockedAndFailedRows(t *testing.T) {
	states := syncOutcomeStates(portfoliosync.ApplyResult{
		BlockedItems: []portfoliosync.BlockedItem{{ID: "iss_a", Reason: "unknown label", Hint: "create it"}},
		FailedItems:  []portfoliosync.FailedItem{{ID: "iss_b", Error: "update work item: invalid", Hint: "fix it"}},
	})
	if got := states["iss_a"]; got.Status != syncExecutionBlocked || !strings.Contains(got.Error, "create it") {
		t.Fatalf("iss_a=%+v", got)
	}
	if got := states["iss_b"]; got.Status != syncExecutionFailed || !strings.Contains(got.Error, "invalid") {
		t.Fatalf("iss_b=%+v", got)
	}
	if _, ok := states["iss_c"]; ok {
		t.Fatal("rows without problems must not get a state")
	}
}

func TestSyncWithFailedItemsKeepsThoseRowsInThePlan(t *testing.T) {
	m := Model{
		busy:         true,
		syncSelected: map[string]bool{"ok": true, "bad": true, "blocked": true},
		resolutions:  map[string]portfoliosync.ConflictPolicy{"bad": portfoliosync.ConflictLocal},
		syncExecution: map[string]syncExecutionState{
			"ok": {Status: syncExecutionSyncing}, "bad": {Status: syncExecutionSyncing}, "blocked": {Status: syncExecutionSyncing},
		},
	}
	request := syncBatchRequest{ItemIDs: []string{"ok", "bad", "blocked"}, RowIDs: []string{"bad", "blocked", "ok"}}
	result := portfoliosync.ApplyResult{
		Updated: 1, Failed: 1, Blocked: 1, SyncedIDs: []string{"ok"},
		FailedItems:  []portfoliosync.FailedItem{{ID: "bad", Error: "update work item: rejected"}},
		BlockedItems: []portfoliosync.BlockedItem{{ID: "blocked", Reason: "unknown label"}},
	}

	updated, cmd := m.Update(syncApplyMsg{request: request, result: result})
	got := updated.(Model)
	if cmd == nil {
		t.Fatal("expected a reload")
	}
	if len(got.syncAppliedAfterLoad) != 1 || got.syncAppliedAfterLoad[0] != "ok" {
		t.Fatalf("rows removed after reload=%v, want only ok", got.syncAppliedAfterLoad)
	}
	if got.syncExecution["bad"].Status != syncExecutionFailed || got.syncExecution["blocked"].Status != syncExecutionBlocked {
		t.Fatalf("execution=%+v", got.syncExecution)
	}
	if !got.syncSelected["bad"] || got.resolutions["bad"] != portfoliosync.ConflictLocal {
		t.Fatal("the failed row must keep the user's selection and choices")
	}
	if got.syncSelected["ok"] {
		t.Fatal("the synced row must leave the selection")
	}
	if !strings.Contains(got.status, "1 failed") || !strings.Contains(got.status, "stay in the plan") {
		t.Fatalf("status=%q", got.status)
	}
}

func TestStoppedSyncReloadsTheRowsItSynchronized(t *testing.T) {
	m := Model{busy: true, syncExecution: map[string]syncExecutionState{}}
	request := syncBatchRequest{ItemIDs: []string{"a", "b", "c"}, RowIDs: []string{"a", "b", "c"}}
	result := portfoliosync.ApplyResult{Created: 1, SyncedIDs: []string{"a"}}
	stop := errors.New("GitLab appears unavailable after 3 consecutive failures; stopping")

	updated, cmd := m.Update(syncApplyMsg{request: request, result: result, err: stop})
	got := updated.(Model)
	if cmd == nil || len(got.syncAppliedAfterLoad) != 1 || got.syncAppliedAfterLoad[0] != "a" {
		t.Fatalf("expected a reload removing a, got %v", got.syncAppliedAfterLoad)
	}
	for _, id := range []string{"b", "c"} {
		if got.syncExecution[id].Status != syncExecutionFailed {
			t.Fatalf("%s not marked as failed: %+v", id, got.syncExecution)
		}
	}
	if got.syncErrAfterLoad == nil {
		t.Fatal("the error must survive the reload")
	}
}

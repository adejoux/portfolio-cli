package tui

import (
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

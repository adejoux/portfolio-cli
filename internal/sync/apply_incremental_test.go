package sync

import (
	"fmt"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

// incrementalFixture links n issues and records a recent remote scan, as a
// plan run just before apply would.
func incrementalFixture(t *testing.T, n int, scannedAt time.Time) (*applyFixture, []*domain.WorkItem, []string) {
	t.Helper()
	f := newApplyFixture(t)
	var items []*domain.WorkItem
	var remoteIDs []string
	for i := 0; i < n; i++ {
		remoteID := f.gitlab.addRemote("Issue", fmt.Sprintf("Issue %03d", i), "OPEN")
		remoteIDs = append(remoteIDs, remoteID)
		items = append(items, f.issue(t, fmt.Sprintf("iss_%03d", i), "", remoteID))
	}
	f.baseline(t, items...)
	snapshot, err := f.store.Load("gl")
	if err != nil {
		t.Fatal(err)
	}
	snapshot.RemoteScanAt = scannedAt
	snapshot.RemoteFullScanAt = scannedAt
	if err := f.store.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	f.gitlab.mu.Lock()
	f.gitlab.calls = map[string]int{}
	f.gitlab.mu.Unlock()
	return f, items, remoteIDs
}

func TestApplyReadsOnlyRecentlyUpdatedItemsForLargeSelections(t *testing.T) {
	f, items, remoteIDs := incrementalFixture(t, 120, time.Now().UTC().Add(-10*time.Minute))
	remote := f.gitlab.item(remoteIDs[7])
	remote.Title = "Changed in GitLab"
	remote.UpdatedAt = time.Now().UTC().Truncate(time.Second)

	result, err := f.apply(t, items, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Pulled != 1 || items[7].Title != "Changed in GitLab" {
		t.Fatalf("remote change not pulled: %+v", result)
	}
	if got := f.gitlab.count("WorkItemsBatchSummary"); got != 0 {
		t.Fatalf("summary batches = %d, want 0 (feed only)", got)
	}
	if got := f.gitlab.count("UpdatedGroupWorkItems"); got != 1 {
		t.Fatalf("feed requests = %d, want 1", got)
	}
	if got := f.gitlab.count("WorkItemsBatchDetails"); got != 1 {
		t.Fatalf("detail batches = %d, want 1 (only the changed item)", got)
	}
}

func TestApplyStillReadsItemsChangedLocallyWithAnIncrementalScan(t *testing.T) {
	f, items, remoteIDs := incrementalFixture(t, 120, time.Now().UTC().Add(-10*time.Minute))
	items[3].Title = "Changed locally"
	if err := f.repo.Save(items[3]); err != nil {
		t.Fatal(err)
	}
	// Deleted in GitLab while changed locally: found missing by the detail read.
	items[4].Title = "Edited, but gone in GitLab"
	if err := f.repo.Save(items[4]); err != nil {
		t.Fatal(err)
	}
	f.gitlab.mu.Lock()
	delete(f.gitlab.items, remoteIDs[4])
	f.gitlab.mu.Unlock()

	result, err := f.apply(t, items, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Updated != 1 || f.gitlab.item(remoteIDs[3]).Title != "Changed locally" {
		t.Fatalf("local change not pushed: %+v", result)
	}
	if b := blockedItem(result, items[4].ID); b == nil {
		t.Fatalf("item deleted in GitLab should be blocked: %+v", result)
	}
}

func TestApplyUsesFullSummariesWhenVerificationIsDue(t *testing.T) {
	f, items, _ := incrementalFixture(t, 120, time.Now().UTC().Add(-48*time.Hour))
	if _, err := f.apply(t, items, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	if f.gitlab.count("WorkItemsBatchSummary") == 0 || f.gitlab.count("UpdatedGroupWorkItems") != 0 {
		t.Fatalf("expected a full summary scan, calls: summary=%d feed=%d",
			f.gitlab.count("WorkItemsBatchSummary"), f.gitlab.count("UpdatedGroupWorkItems"))
	}
}

func TestApplyUsesSummariesForSmallSelections(t *testing.T) {
	f, items, _ := incrementalFixture(t, 10, time.Now().UTC().Add(-10*time.Minute))
	if _, err := f.apply(t, items, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	if f.gitlab.count("WorkItemsBatchSummary") != 1 || f.gitlab.count("UpdatedGroupWorkItems") != 0 {
		t.Fatalf("calls: summary=%d feed=%d", f.gitlab.count("WorkItemsBatchSummary"), f.gitlab.count("UpdatedGroupWorkItems"))
	}
}

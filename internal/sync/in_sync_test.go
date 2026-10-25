package sync

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

// A sync that wrote an item to GitLab but stopped before saving its baseline
// leaves both sides changed relative to the old baseline, with equal values.
func TestApplyAdoptsBaselineWhenBothSidesAlreadyMatch(t *testing.T) {
	f := newApplyFixture(t)
	remoteID := f.gitlab.addRemote("Issue", "Before", "OPEN")
	item := f.issue(t, "iss_a", "", remoteID)
	f.baseline(t, item)

	item.Title = "After"
	if err := f.repo.Save(item); err != nil {
		t.Fatal(err)
	}
	remote := f.gitlab.item(remoteID)
	remote.Title = "After"
	remote.UpdatedAt = remote.UpdatedAt.Add(time.Hour)

	result, err := f.apply(t, []*domain.WorkItem{item}, ApplyOptions{ConflictPolicy: ConflictFail})
	if err != nil {
		t.Fatal(err)
	}
	if result.Blocked != 0 || result.Skipped != 1 || f.gitlab.count("UpdateWorkItem") != 0 {
		t.Fatalf("matching sides must not conflict or be written: %+v", result)
	}
	snapshot, err := f.store.Load("gl")
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshot.Items[item.ID]; got.Checksum != Checksum(item) || !got.RemoteUpdatedAt.Equal(remote.UpdatedAt) {
		t.Fatalf("baseline not adopted: %+v", got)
	}

	plan, err := RemotePlan(t.Context(), f.cfg, "gl", []*domain.WorkItem{item}, f.store, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range plan.Changes {
		if change.ID == item.ID && change.Action != ActionNoop {
			t.Fatalf("plan after adoption: %+v", change)
		}
	}
}

func TestPlanDoesNotReportConflictWhenBothSidesMatch(t *testing.T) {
	f := newApplyFixture(t)
	remoteID := f.gitlab.addRemote("Issue", "Before", "OPEN")
	item := f.issue(t, "iss_a", "", remoteID)
	f.baseline(t, item)
	item.Title = "After"
	if err := f.repo.Save(item); err != nil {
		t.Fatal(err)
	}
	remote := f.gitlab.item(remoteID)
	remote.Title = "After"
	remote.UpdatedAt = remote.UpdatedAt.Add(time.Hour)

	plan, err := RemotePlanWithOptions(t.Context(), f.cfg, "gl", []*domain.WorkItem{item}, f.store, false, nil, RemotePlanOptions{Full: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range plan.Changes {
		if change.ID == item.ID && change.Action != ActionNoop {
			t.Fatalf("matching sides reported as %s", change.Action)
		}
	}
}

// Parents are compared by title in diffs; two epics with the same title must
// still count as different parents.
func TestApplyMovesItemBetweenParentsWithTheSameTitle(t *testing.T) {
	f := newApplyFixture(t)
	epicA := f.gitlab.addRemote("Epic", "Platform", "OPEN")
	epicB := f.gitlab.addRemote("Epic", "Platform", "OPEN")
	issueID := f.gitlab.addRemote("Issue", "Task", "OPEN")
	f.gitlab.item(issueID).ParentID = epicA

	asEpic := func(w *domain.WorkItem) { w.Kind = domain.KindEpic; w.Project = "" }
	a := f.issue(t, "epc_a", "", epicA, asEpic)
	b := f.issue(t, "epc_b", "", epicB, asEpic)
	issue := f.issue(t, "iss_task", "", issueID, func(w *domain.WorkItem) { w.Parent = "epc_a" })
	f.baseline(t, a, b, issue)

	issue.Parent = "epc_b"
	if err := f.repo.Save(issue); err != nil {
		t.Fatal(err)
	}
	result, err := f.apply(t, []*domain.WorkItem{a, b, issue}, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Updated != 1 || f.gitlab.item(issueID).ParentID != epicB {
		t.Fatalf("parent change was not pushed: %+v parent=%s", result, f.gitlab.item(issueID).ParentID)
	}
}

// Baselines are written in batches. If the process dies before a batch is
// written, the next sync must neither report conflicts nor write again.
func TestApplyRecoversFromBaselinesLostBeforeTheyWereWritten(t *testing.T) {
	f := newApplyFixture(t)
	var items []*domain.WorkItem
	for i := 0; i < 5; i++ {
		remoteID := f.gitlab.addRemote("Issue", fmt.Sprintf("Item %d", i), "OPEN")
		items = append(items, f.issue(t, fmt.Sprintf("iss_%d", i), "", remoteID))
	}
	items = append(items, f.issue(t, "iss_new", "Created", ""))
	f.baseline(t, items[:5]...)
	stale, err := os.ReadFile(f.store.path("gl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items[:5] {
		item.Title += " (edited)"
		if err := f.repo.Save(item); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.apply(t, items, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	writes := f.gitlab.count("UpdateWorkItem") + f.gitlab.count("CreateWorkItem")

	// Simulate a crash before the state file was written.
	if err := os.WriteFile(f.store.path("gl"), stale, 0o644); err != nil {
		t.Fatal(err)
	}
	reloaded := make([]*domain.WorkItem, 0, len(items))
	for _, item := range items {
		fresh, err := f.repo.Find(domain.KindIssue, item.ID)
		if err != nil {
			t.Fatal(err)
		}
		reloaded = append(reloaded, fresh)
	}
	result, err := f.apply(t, reloaded, ApplyOptions{ConflictPolicy: ConflictFail})
	if err != nil {
		t.Fatal(err)
	}
	if result.Blocked != 0 || result.Created != 0 || result.Updated != 0 {
		t.Fatalf("second run after a lost state write: %+v", result)
	}
	if got := f.gitlab.count("UpdateWorkItem") + f.gitlab.count("CreateWorkItem"); got != writes {
		t.Fatalf("GitLab writes went from %d to %d", writes, got)
	}
}

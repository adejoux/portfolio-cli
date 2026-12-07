package sync

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

// dormantFixture links two old closed issues and two active ones, with a
// recent scan and a full verification due.
func dormantFixture(t *testing.T) (*applyFixture, []*domain.WorkItem, []string) {
	t.Helper()
	f := newApplyFixture(t)
	f.cfg.Sync.DormantAfter = "180d"
	old := time.Now().UTC().AddDate(-1, 0, 0).Truncate(time.Second)
	var items []*domain.WorkItem
	var ids []string
	for i, state := range []string{"CLOSED", "CLOSED", "CLOSED", "OPEN"} {
		id := f.gitlab.addRemote("Issue", fmt.Sprintf("Issue %d", i), state)
		if i < 2 {
			f.gitlab.item(id).UpdatedAt = old // dormant
		}
		ids = append(ids, id)
		items = append(items, f.issue(t, fmt.Sprintf("iss_%d", i), "", id))
	}
	f.baseline(t, items...)
	snapshot, err := f.store.Load("gl")
	if err != nil {
		t.Fatal(err)
	}
	snapshot.RemoteScanAt = time.Now().UTC().Add(-10 * time.Minute)
	snapshot.RemoteFullScanAt = time.Now().UTC().Add(-48 * time.Hour)
	if err := f.store.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	f.gitlab.mu.Lock()
	f.gitlab.summarized = nil
	f.gitlab.mu.Unlock()
	return f, items, ids
}

func TestDormancyRules(t *testing.T) {
	f, items, _ := dormantFixture(t)
	snapshot, err := f.store.Load("gl")
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDormancy(f.cfg, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if got := d.WorkItems(items, "gl", snapshot); len(got) != 2 || !got["iss_0"] || !got["iss_1"] {
		t.Fatalf("dormant=%v, want the two old closed issues", got)
	}

	edited := *items[0]
	edited.Title = "Edited locally"
	if d.WorkItem(&edited, "gl", snapshot) {
		t.Fatal("a local edit makes the item active")
	}
	snapshot.PendingRemoteChanges[items[1].Remotes["gl"].ID] = time.Now()
	if d.WorkItem(items[1], "gl", snapshot) {
		t.Fatal("a pending GitLab change makes the item active")
	}
	f.cfg.Sync.DormantAfter = ""
	if off, _ := NewDormancy(f.cfg, time.Now()); off.Enabled() || off.WorkItem(items[0], "gl", snapshot) {
		t.Fatal("dormancy is off without sync.dormant_after")
	}

	milestone := &domain.Milestone{ID: "mil_1", Slug: "q1", Title: "Q1", State: "closed"}
	only := []*domain.WorkItem{{ID: "a", Milestone: "q1"}, {ID: "b", Milestone: "Q1"}, {ID: "c", Milestone: "q2"}}
	if !d.Milestone(milestone, only, map[string]bool{"a": true, "b": true}) {
		t.Fatal("a closed milestone whose items are all dormant is dormant")
	}
	if d.Milestone(milestone, only, map[string]bool{"a": true}) {
		t.Fatal("an active item keeps its milestone active")
	}
	milestone.State = "active"
	if d.Milestone(milestone, only, map[string]bool{"a": true, "b": true}) {
		t.Fatal("an open milestone is never dormant")
	}
}

func TestFullVerificationSkipsDormantItems(t *testing.T) {
	f, items, ids := dormantFixture(t)
	// GitLab deleted a dormant item and reopened the other one.
	f.gitlab.mu.Lock()
	delete(f.gitlab.items, ids[0])
	f.gitlab.mu.Unlock()
	reopened := f.gitlab.item(ids[1])
	reopened.State = "OPEN"
	reopened.UpdatedAt = time.Now().UTC().Truncate(time.Second)

	plan, err := RemotePlanWithOptions(t.Context(), f.cfg, "gl", items, f.store, false, nil, RemotePlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.FullVerification || plan.Dormant != 2 {
		t.Fatalf("full=%v dormant=%d", plan.FullVerification, plan.Dormant)
	}
	f.gitlab.mu.Lock()
	summarized := append([]string(nil), f.gitlab.summarized...)
	f.gitlab.mu.Unlock()
	if slices.Contains(summarized, ids[0]) || slices.Contains(summarized, ids[1]) || !slices.Contains(summarized, ids[2]) {
		t.Fatalf("summaries read %v, want only the active items", summarized)
	}
	if got := planChange(plan, "iss_0").Action; got != ActionNoop {
		t.Fatalf("a dormant item deleted in GitLab is not verified: action=%s", got)
	}
	if got := planChange(plan, "iss_1").Action; got != ActionPull {
		t.Fatalf("a dormant item changed in GitLab is pulled: action=%s", got)
	}

	// R (forced) still verifies everything.
	plan, err = RemotePlanWithOptions(t.Context(), f.cfg, "gl", items, f.store, false, nil, RemotePlanOptions{Full: true})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Dormant != 0 || planChange(plan, "iss_0").Action != ActionBlocked {
		t.Fatalf("forced verification: dormant=%d action=%s", plan.Dormant, planChange(plan, "iss_0").Action)
	}
}

func TestApplyPullsAReopenedDormantItem(t *testing.T) {
	f, items, ids := dormantFixture(t)
	reopened := f.gitlab.item(ids[0])
	reopened.State = "OPEN"
	reopened.Title = "Reopened"
	reopened.UpdatedAt = time.Now().UTC().Truncate(time.Second)

	result, err := f.apply(t, items, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Pulled != 1 || items[0].State != "open" || items[0].Title != "Reopened" {
		t.Fatalf("result=%+v item=%+v", result, items[0])
	}
	snapshot, _ := f.store.Load("gl")
	d, _ := NewDormancy(f.cfg, time.Now().UTC())
	if d.WorkItem(items[0], "gl", snapshot) {
		t.Fatal("a pulled item is active again")
	}
}

func planChange(plan Plan, id string) Change {
	for _, change := range plan.Changes {
		if change.ID == id {
			return change
		}
	}
	return Change{}
}

func TestActiveCollectionsLeaveOutDormantOwners(t *testing.T) {
	f, items, _ := dormantFixture(t)
	snapshot, err := f.store.Load("gl")
	if err != nil {
		t.Fatal(err)
	}
	items[0].Milestone = "old"
	items[1].Milestone = "old"
	items[3].Milestone = "current"
	// The local milestone field is part of the checksum: record it.
	f.baseline(t, items...)
	if snapshot, err = f.store.Load("gl"); err != nil {
		t.Fatal(err)
	}
	snapshot.Collections = map[string]CollectionSnapshot{
		"m-old":     {Kind: CollectionMilestone, LocalID: "mil_old"},
		"m-current": {Kind: CollectionMilestone, LocalID: "mil_current"},
		"e-old":     {Kind: CollectionEpic, LocalID: "iss_0"},
		"p-api":     {Kind: CollectionProject, LocalID: "api"},
	}
	milestones := []*domain.Milestone{
		{ID: "mil_old", Slug: "old", Title: "Old", State: "closed"},
		{ID: "mil_current", Slug: "current", Title: "Current", State: "closed"},
	}
	d, _ := NewDormancy(f.cfg, time.Now().UTC())
	active := activeCollections(d, "gl", snapshot, items, milestones)
	if _, ok := active["m-old"]; ok {
		t.Fatal("a dormant milestone's collection is not read")
	}
	if _, ok := active["e-old"]; ok {
		t.Fatal("a dormant epic's collection is not read")
	}
	for _, key := range []string{"m-current", "p-api"} {
		if _, ok := active[key]; !ok {
			t.Fatalf("collection %s must stay active", key)
		}
	}
}

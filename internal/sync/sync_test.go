package sync

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestPlannerCreatesUnlinkedItem(t *testing.T) {
	store := NewStore(t.TempDir())
	planner := NewPlanner(store)
	item := &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", State: "open"}

	plan, err := planner.Plan("gitlab-main", []*domain.WorkItem{item})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Changes) != 1 || plan.Changes[0].Action != ActionCreate {
		t.Fatalf("expected create action, got %#v", plan.Changes)
	}
}

func TestPlannerDetectsNoopAgainstSnapshot(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	item := &domain.WorkItem{
		ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", State: "open",
		Remotes: map[string]domain.RemoteRef{"gitlab-main": {ID: "gid://gitlab/WorkItem/1"}},
	}
	if err := store.Save(SnapshotFromItems("gitlab-main", []*domain.WorkItem{item})); err != nil {
		t.Fatal(err)
	}

	plan, err := NewPlanner(store).Plan("gitlab-main", []*domain.WorkItem{item})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Changes) != 1 || plan.Changes[0].Action != ActionNoop {
		t.Fatalf("expected noop action, got %#v", plan.Changes)
	}
}

func TestPlannerDetectsUpdate(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	item := &domain.WorkItem{
		ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", State: "open",
		Remotes: map[string]domain.RemoteRef{"gitlab-main": {ID: "gid://gitlab/WorkItem/1"}},
	}
	if err := store.Save(SnapshotFromItems("gitlab-main", []*domain.WorkItem{item})); err != nil {
		t.Fatal(err)
	}
	item.Description = "changed"

	plan, err := NewPlanner(store).Plan("gitlab-main", []*domain.WorkItem{item})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Changes) != 1 || plan.Changes[0].Action != ActionUpdate {
		t.Fatalf("expected update action, got %#v", plan.Changes)
	}
}

package sync

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestTopologicalOrderParentBeforeChildAcrossKinds(t *testing.T) {
	root := &domain.WorkItem{ID: "e1", Kind: domain.KindEpic, Title: "Root"}
	child := &domain.WorkItem{ID: "e2", Kind: domain.KindEpic, Title: "Child", Parent: "e1"}
	issue := &domain.WorkItem{ID: "i1", Kind: domain.KindIssue, Title: "Issue", Parent: "e2", Project: "p1"}
	got, err := topologicalOrder([]*domain.WorkItem{issue, child, root})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"e1", "e2", "i1"}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("position %d: got %s want %s", i, got[i].ID, id)
		}
	}
}

func TestTopologicalOrderDetectsCycle(t *testing.T) {
	a := &domain.WorkItem{ID: "a", Kind: domain.KindEpic, Parent: "b"}
	b := &domain.WorkItem{ID: "b", Kind: domain.KindEpic, Parent: "a"}
	if _, err := topologicalOrder([]*domain.WorkItem{a, b}); err == nil {
		t.Fatal("expected cycle error")
	}
}

func TestLabelDiff(t *testing.T) {
	add, remove := labelDiff([]string{"a", "b"}, []string{"b", "c"})
	if len(add) != 1 || add[0] != "c" || len(remove) != 1 || remove[0] != "a" {
		t.Fatalf("add=%v remove=%v", add, remove)
	}
}

func TestApplyOptionsConflictPolicyForUsesPerItemOverride(t *testing.T) {
	opts := ApplyOptions{
		ConflictPolicy: ConflictFail,
		ConflictOverrides: map[string]ConflictPolicy{
			"iss_1": ConflictRemote,
			"epc_1": ConflictLocal,
		},
	}
	if got := opts.conflictPolicyFor("iss_1"); got != ConflictRemote {
		t.Fatalf("iss_1 policy = %q, want %q", got, ConflictRemote)
	}
	if got := opts.conflictPolicyFor("epc_1"); got != ConflictLocal {
		t.Fatalf("epc_1 policy = %q, want %q", got, ConflictLocal)
	}
	if got := opts.conflictPolicyFor("iss_other"); got != ConflictFail {
		t.Fatalf("fallback policy = %q, want %q", got, ConflictFail)
	}
}

func TestApplyOptionsSelectedFiltersIDs(t *testing.T) {
	opts := ApplyOptions{ItemIDs: []string{"iss_1", "epc_2"}}
	if !opts.selected("iss_1") || !opts.selected("epc_2") {
		t.Fatal("expected selected IDs to be included")
	}
	if opts.selected("iss_3") {
		t.Fatal("unexpected unselected ID")
	}
	if !(ApplyOptions{}).selected("anything") {
		t.Fatal("empty ItemIDs should mean apply all")
	}
}

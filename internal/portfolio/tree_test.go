package portfolio

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestBuildCreatesNestedOpenPortfolio(t *testing.T) {
	root := &domain.WorkItem{ID: "epc_root", Slug: "root", Kind: domain.KindEpic, Title: "Root", State: "open"}
	child := &domain.WorkItem{ID: "epc_child", Slug: "child", Kind: domain.KindEpic, Title: "Child", State: "open", Parent: "root"}
	closed := &domain.WorkItem{ID: "epc_closed", Slug: "closed", Kind: domain.KindEpic, Title: "Closed", State: "closed"}
	issue := &domain.WorkItem{ID: "iss_one", Kind: domain.KindIssue, Title: "Issue", State: "open", Parent: "epc_child"}

	tree, err := Build([]*domain.WorkItem{root, child, closed}, []*domain.WorkItem{issue}, BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if tree.TotalEpics != 2 || tree.TotalIssues != 1 {
		t.Fatalf("unexpected totals: %+v", tree)
	}
	if len(tree.Roots) != 1 || len(tree.Roots[0].Children) != 1 {
		t.Fatalf("unexpected hierarchy: %+v", tree.Roots)
	}
	if len(tree.Roots[0].Children[0].Issues) != 1 {
		t.Fatal("issue was not attached to child epic")
	}
}

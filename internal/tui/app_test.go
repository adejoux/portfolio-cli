package tui

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
	portfoliosync "github.com/example/portfolio-cli/internal/sync"
)

func TestPortfolioRowsKeepEpicHierarchy(t *testing.T) {
	m := Model{
		epics: []*domain.WorkItem{
			{ID: "e1", Kind: domain.KindEpic, Title: "Root", State: "open"},
			{ID: "e2", Kind: domain.KindEpic, Title: "Child", Parent: "e1", State: "open"},
		},
		issues: []*domain.WorkItem{
			{ID: "i1", Kind: domain.KindIssue, Title: "Issue", Parent: "e2", Project: "p1", State: "open"},
		},
		expanded: map[string]bool{},
	}
	rows := m.portfolioRows()
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3", len(rows))
	}
	if rows[0].ID != "e1" || rows[0].Depth != 0 {
		t.Fatalf("unexpected root row: %#v", rows[0])
	}
	if rows[1].ID != "e2" || rows[1].Depth != 1 {
		t.Fatalf("unexpected child row: %#v", rows[1])
	}
	if rows[2].ID != "i1" || rows[2].Depth != 2 {
		t.Fatalf("unexpected issue row: %#v", rows[2])
	}
}

func TestResolveSelectedStoresPerItemDecision(t *testing.T) {
	m := Model{
		page:        PageSync,
		rows:        []row{{ID: "i1", Action: portfoliosync.ActionConflict, Title: "Issue"}},
		resolutions: map[string]portfoliosync.ConflictPolicy{},
	}
	m.resolveSelected(portfoliosync.ConflictRemote)
	if got := m.resolutions["i1"]; got != portfoliosync.ConflictRemote {
		t.Fatalf("resolution = %q, want %q", got, portfoliosync.ConflictRemote)
	}
}

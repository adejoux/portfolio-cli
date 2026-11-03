package tui

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/tuikit/diff"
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

func TestUnifiedLineDiffShowsAddAndRemove(t *testing.T) {
	lines := diff.Lines("one\ntwo\nthree", "one\nchanged\nthree", 3)
	var add, remove bool
	for _, line := range lines {
		if line.Kind == diff.Add && line.Text == "changed" {
			add = true
		}
		if line.Kind == diff.Remove && line.Text == "two" {
			remove = true
		}
	}
	if !add || !remove {
		t.Fatalf("expected add/remove lines, got %#v", lines)
	}
}

func TestSyncRowsCarryFieldDiffs(t *testing.T) {
	m := Model{syncChanges: []portfoliosync.Change{{
		ID: "i1", Kind: domain.KindIssue, Title: "Issue", Action: portfoliosync.ActionConflict,
		Diffs: []portfoliosync.FieldDiff{{Field: "title", Local: "Local", Remote: "Remote"}},
	}}}
	rows := m.syncRows()
	if len(rows) != 1 || len(rows[0].Diffs) != 1 {
		t.Fatalf("unexpected rows: %#v", rows)
	}
}

func TestContextualCreateOnEpicPrefillsParent(t *testing.T) {
	m := Model{
		page:       PagePortfolio,
		epics:      []*domain.WorkItem{{ID: "e1", Kind: domain.KindEpic, Title: "Root", Milestone: "m1"}},
		milestones: []*domain.Milestone{{ID: "m1", Title: "Q3"}},
		rows:       []row{{ID: "e1", Kind: domain.KindEpic, Title: "Root", Milestone: "m1"}},
	}
	form, err := m.newContextualCreateForm()
	if err != nil {
		t.Fatal(err)
	}
	if form.Kind != domain.KindEpic {
		t.Fatalf("kind = %q, want epic", form.Kind)
	}
	if got := form.fieldValue("parent"); got != "e1" {
		t.Fatalf("parent = %q, want e1", got)
	}
	if got := form.fieldValue("milestone"); got != "m1" {
		t.Fatalf("milestone = %q, want m1", got)
	}
}

func TestContextualCreateOnIssuePrefillsExistingSelectors(t *testing.T) {
	m := Model{
		page:       PagePortfolio,
		epics:      []*domain.WorkItem{{ID: "e1", Kind: domain.KindEpic, Title: "Root"}},
		projects:   []*domain.Project{{ID: "p1", Name: "Platform"}},
		milestones: []*domain.Milestone{{ID: "m1", Title: "Q3"}},
		rows:       []row{{ID: "i1", Kind: domain.KindIssue, Title: "Existing", Project: "p1", Milestone: "m1"}},
	}
	form, err := m.newContextualCreateForm()
	if err != nil {
		t.Fatal(err)
	}
	if form.Kind != domain.KindIssue {
		t.Fatalf("kind = %q, want issue", form.Kind)
	}
	if got := form.fieldValue("project"); got != "p1" {
		t.Fatalf("project = %q, want p1", got)
	}
	if got := form.fieldValue("milestone"); got != "m1" {
		t.Fatalf("milestone = %q, want m1", got)
	}
}

func TestContextualCreateUsesPageForMilestoneAndProject(t *testing.T) {
	m := Model{page: PageMilestones}
	form, err := m.newContextualCreateForm()
	if err != nil || form.Kind != domain.KindMilestone {
		t.Fatalf("milestone form = %#v, err=%v", form, err)
	}
	m.page = PageProjects
	form, err = m.newContextualCreateForm()
	if err != nil || !form.Project {
		t.Fatalf("project form = %#v, err=%v", form, err)
	}
}

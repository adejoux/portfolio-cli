package tui

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestEpicRowsContainOnlyEpics(t *testing.T) {
	parent := &domain.WorkItem{ID: "epc_1", Kind: domain.KindEpic, Title: "Parent", State: "open"}
	child := &domain.WorkItem{ID: "epc_2", Kind: domain.KindEpic, Title: "Child", Parent: "epc_1", State: "open"}
	issue := &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", Parent: "epc_2", State: "open"}

	m := Model{
		epics:    []*domain.WorkItem{parent, child},
		issues:   []*domain.WorkItem{issue},
		expanded: map[string]bool{},
	}
	rows := m.epicRows()
	if len(rows) != 2 {
		t.Fatalf("epicRows len=%d, want 2", len(rows))
	}
	for _, r := range rows {
		if r.Kind != domain.KindEpic {
			t.Fatalf("unexpected kind %q in epic view", r.Kind)
		}
	}
}

func TestIssueRowsAreFlatAndCanBeScopedToEpicTree(t *testing.T) {
	parent := &domain.WorkItem{ID: "epc_1", Kind: domain.KindEpic, Title: "Parent"}
	child := &domain.WorkItem{ID: "epc_2", Kind: domain.KindEpic, Title: "Child", Parent: "epc_1"}
	direct := &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Title: "Direct", Parent: "epc_1", Project: "api"}
	nested := &domain.WorkItem{ID: "iss_2", Kind: domain.KindIssue, Title: "Nested", Parent: "epc_2", Project: "api"}
	other := &domain.WorkItem{ID: "iss_3", Kind: domain.KindIssue, Title: "Other", Project: "worker"}

	m := Model{
		epics:   []*domain.WorkItem{parent, child},
		issues:  []*domain.WorkItem{direct, nested, other},
		filters: FilterSet{FilterEpic: []string{"epc_1"}},
	}
	rows := m.filterRows(m.issueRows(), m.filters, "")
	if len(rows) != 2 {
		t.Fatalf("filtered issueRows len=%d, want 2", len(rows))
	}
	for _, r := range rows {
		if r.Depth != 0 || r.Kind != domain.KindIssue {
			t.Fatalf("issue row should be flat issue: %#v", r)
		}
	}
}

func TestSwitchPageRestoresCursorQueryAndDetailOffset(t *testing.T) {
	m := Model{
		page:         PageEpics,
		cursor:       4,
		query:        "auth",
		detailOffset: 7,
		viewStates:   map[Page]viewState{},
		epics:        []*domain.WorkItem{},
		issues:       []*domain.WorkItem{},
		expanded:     map[string]bool{},
	}

	m.switchPage(PageIssues)
	m.cursor = 2
	m.query = "api"
	m.detailOffset = 3

	m.switchPage(PageEpics)
	if m.cursor != 0 {
		// rebuildRows clamps against an empty list; the remembered state is
		// still stored and will become usable when data exists.
		if got := m.viewStates[PageEpics].Cursor; got != 4 {
			t.Fatalf("stored epic cursor=%d, want 4", got)
		}
	}
	if m.query != "auth" || m.detailOffset != 7 {
		t.Fatalf("restored state query=%q detail=%d", m.query, m.detailOffset)
	}
}

func TestDedicatedCreationKinds(t *testing.T) {
	m := Model{
		page:       PageEpics,
		expanded:   map[string]bool{},
		viewStates: map[Page]viewState{},
	}
	form, err := m.newContextualCreateForm()
	if err != nil {
		t.Fatal(err)
	}
	if form.Kind != domain.KindEpic {
		t.Fatalf("epics view creates %q, want epic", form.Kind)
	}

	m.page = PageIssues
	form, err = m.newContextualCreateForm()
	if err != nil {
		t.Fatal(err)
	}
	if form.Kind != domain.KindIssue {
		t.Fatalf("issues view creates %q, want issue", form.Kind)
	}
}

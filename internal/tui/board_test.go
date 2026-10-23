package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestBoardGroupsIssuesByStatusAndFilters(t *testing.T) {
	m := Model{
		milestones: []*domain.Milestone{{ID: "mil_1", Title: "Q3", State: "active"}},
		filters:    FilterSet{FilterMilestone: []string{"mil_1"}},
		issues: []*domain.WorkItem{
			{ID: "i1", Kind: domain.KindIssue, Title: "Todo", Milestone: "mil_1", Status: "To do"},
			{ID: "i2", Kind: domain.KindIssue, Title: "Doing", Milestone: "mil_1", Status: "In progress"},
			{ID: "i3", Kind: domain.KindIssue, Title: "Other", Milestone: "mil_2", Status: "Done"},
		},
	}
	cols := m.boardColumns()
	counts := map[string]int{}
	for _, c := range cols {
		counts[c.Name] = len(c.Items)
	}
	if counts["To do"] != 1 || counts["In progress"] != 1 || counts["Done"] != 0 {
		t.Fatalf("unexpected board counts: %#v", counts)
	}
}

func TestBoardEmptyIssueStatusFallsBackToTodo(t *testing.T) {
	m := Model{
		milestones: []*domain.Milestone{{ID: "mil_1", Title: "Q3"}},
		issues:     []*domain.WorkItem{{ID: "i1", Kind: domain.KindIssue, Milestone: "mil_1"}},
	}
	cols := m.boardColumns()
	for _, c := range cols {
		if c.Name == "To do" && len(c.Items) == 1 {
			return
		}
	}
	t.Fatal("expected issue without status in To do")
}

func TestBoardCanShowEpics(t *testing.T) {
	m := Model{
		boardKind: domain.KindEpic,
		epics: []*domain.WorkItem{
			{ID: "e1", Kind: domain.KindEpic, Title: "Platform", Status: "In progress"},
		},
		issues: []*domain.WorkItem{
			{ID: "i1", Kind: domain.KindIssue, Title: "Issue", Status: "In progress"},
		},
	}
	cols := m.boardColumns()
	for _, col := range cols {
		if col.Name == "In progress" {
			if len(col.Items) != 1 || col.Items[0].ID != "e1" {
				t.Fatalf("epic board items = %#v", col.Items)
			}
			return
		}
	}
	t.Fatal("In progress column not found")
}

func TestBoardKeyboardTogglesKindAndOpensDetails(t *testing.T) {
	m := Model{
		page: PageBoard,
		issues: []*domain.WorkItem{
			{ID: "i1", Kind: domain.KindIssue, Title: "Issue", Status: "To do"},
		},
		epics: []*domain.WorkItem{
			{ID: "e1", Kind: domain.KindEpic, Title: "Epic", Status: "To do"},
		},
	}
	updated, _ := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := updated.(Model)
	if !got.detailView {
		t.Fatal("Enter should open details for the selected board item")
	}

	got.detailView = false
	updated, _ = got.handleKey(tea.KeyPressMsg{Code: tea.KeyTab})
	got = updated.(Model)
	if got.boardKindValue() != domain.KindEpic {
		t.Fatalf("board kind = %q, want epic", got.boardKindValue())
	}
}

func TestBoardCardsShowResponsiveLabels(t *testing.T) {
	m := Model{
		page:  PageBoard,
		theme: themeByName("dark"),
		issues: []*domain.WorkItem{
			{ID: "i1", Kind: domain.KindIssue, Title: "Issue", Status: "To do", Labels: []string{"backend", "oauth"}},
		},
	}
	m.styles = stylesFor(m.theme)
	got := m.renderBoard(100, 20)
	if !strings.Contains(got, "#backend") || !strings.Contains(got, "#oauth") {
		t.Fatalf("board card does not show its labels: %q", got)
	}
}

func TestBoardSearchRanksMatchesWithinEachColumn(t *testing.T) {
	m := Model{
		page:  PageBoard,
		query: "plat",
		issues: []*domain.WorkItem{
			{ID: "scattered", Kind: domain.KindIssue, Title: "A product labels and templates", Status: "To do"},
			{ID: "consecutive", Kind: domain.KindIssue, Title: "Z platform API", Status: "To do"},
		},
	}
	for _, column := range m.boardColumns() {
		if column.Name == "To do" {
			if len(column.Items) != 2 || column.Items[0].ID != "consecutive" {
				t.Fatalf("ranked board items = %#v", column.Items)
			}
			return
		}
	}
	t.Fatal("To do column not found")
}

package tui

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestBoardGroupsIssuesByStatusAndMilestone(t *testing.T) {
	m := Model{
		boardMilestone: "mil_1",
		milestones:     []*domain.Milestone{{ID: "mil_1", Title: "Q3", State: "active"}},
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
		boardMilestone: "mil_1",
		milestones:     []*domain.Milestone{{ID: "mil_1", Title: "Q3"}},
		issues:         []*domain.WorkItem{{ID: "i1", Kind: domain.KindIssue, Milestone: "mil_1"}},
	}
	cols := m.boardColumns()
	for _, c := range cols {
		if c.Name == "To do" && len(c.Items) == 1 {
			return
		}
	}
	t.Fatal("expected issue without status in To do")
}

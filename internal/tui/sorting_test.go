package tui

import (
	"testing"
	"time"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestIssueRowsSortByUpdatedAtDescending(t *testing.T) {
	newer := time.Date(2026, time.September, 22, 12, 0, 0, 0, time.UTC)
	older := newer.Add(-time.Hour)
	m := Model{issues: []*domain.WorkItem{
		{ID: "old", Title: "Zeta", UpdatedAt: older},
		{ID: "new", Title: "Alpha", UpdatedAt: newer},
	}}
	rows := m.issueRows()
	if len(rows) != 2 || rows[0].ID != "new" {
		t.Fatalf("issue order = %#v, want newest first", rows)
	}
}

func TestBoardSortsByUpdatedAtWithinStatusColumn(t *testing.T) {
	newer := time.Date(2026, time.September, 22, 12, 0, 0, 0, time.UTC)
	older := newer.Add(-time.Hour)
	m := Model{issues: []*domain.WorkItem{
		{ID: "old", Title: "Zeta", Status: "To do", UpdatedAt: older},
		{ID: "new", Title: "Alpha", Status: "To do", UpdatedAt: newer},
	}}
	for _, column := range m.boardColumns() {
		if column.Name == "To do" {
			if len(column.Items) != 2 || column.Items[0].ID != "new" {
				t.Fatalf("board order = %#v, want newest first", column.Items)
			}
			return
		}
	}
	t.Fatal("To do column not found")
}

package tui

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestWorkItemImportModelKeepsCursorWhenMoreItemsAppend(t *testing.T) {
	m := &workItemImportModel{
		Kind: domain.KindIssue,
		Items: []workItemImportEntry{
			{Kind: domain.KindIssue, IID: "3", Title: "Three"},
			{Kind: domain.KindIssue, IID: "2", Title: "Two"},
		},
		Cursor:      1,
		HasNextPage: true,
		EndCursor:   "cursor-1",
	}
	m.rebuild()
	m.Items = append(m.Items, workItemImportEntry{Kind: domain.KindIssue, IID: "1", Title: "One"})
	m.rebuild()
	if m.Cursor != 1 {
		t.Fatalf("cursor moved after append: %d", m.Cursor)
	}
	if len(m.Visible) != 3 {
		t.Fatalf("visible=%d, want 3", len(m.Visible))
	}
}

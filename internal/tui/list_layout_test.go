package tui

import (
	"strings"
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func testListModel(rows []row) Model {
	m := Model{
		width:  80,
		height: 20,
		theme:  themeByName("dark"),
		rows:   rows,
	}
	m.styles = stylesFor(m.theme)
	return m
}

func TestStatusVisibilityIsGlobalForList(t *testing.T) {
	m := testListModel([]row{
		{ID: "epc_1", Kind: domain.KindEpic, Title: "Short epic", State: "open"},
		{ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", State: "closed", Depth: 8},
	})

	if m.canShowStatusForAllRows(50) {
		t.Fatal("expected statuses to be hidden globally when one row cannot reserve enough title space")
	}

	out := m.renderRows(50, 10)
	if strings.Contains(out, "OPEN") || strings.Contains(out, "CLOSED") {
		t.Fatalf("expected no textual statuses anywhere in list, got %q", out)
	}
}

func TestStatusShownForEntireListWhenThereIsRoom(t *testing.T) {
	m := testListModel([]row{
		{ID: "epc_1", Kind: domain.KindEpic, Title: "Short epic", State: "open"},
		{ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", State: "closed", Depth: 1},
	})

	if !m.canShowStatusForAllRows(80) {
		t.Fatal("expected statuses to be shown globally")
	}

	out := m.renderRows(80, 10)
	if !strings.Contains(out, "OPEN") || !strings.Contains(out, "CLOSED") {
		t.Fatalf("expected all textual statuses, got %q", out)
	}
}

func TestLongTitleNeverCreatesSecondPhysicalRow(t *testing.T) {
	m := testListModel([]row{
		{ID: "iss_1", Kind: domain.KindIssue, Title: strings.Repeat("long-title-", 20), State: "open"},
	})
	out := m.renderRows(48, 10)
	if strings.Count(out, "\n") != 0 {
		t.Fatalf("expected exactly one physical row, got %q", out)
	}
}

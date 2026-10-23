package tui

import (
	"strings"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/charmbracelet/x/ansi"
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

func TestListDoesNotRenderTextualStatuses(t *testing.T) {
	m := testListModel([]row{
		{ID: "epc_1", Kind: domain.KindEpic, Title: "Short epic", State: "open"},
		{ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", State: "closed", Depth: 8},
	})

	out := m.renderRows(50, 10)
	if strings.Contains(out, "OPEN") || strings.Contains(out, "CLOSED") {
		t.Fatalf("expected no textual statuses anywhere in list, got %q", out)
	}
}

func TestListDoesNotReserveSpaceForTextualStatuses(t *testing.T) {
	m := testListModel([]row{
		{ID: "epc_1", Kind: domain.KindEpic, Title: "Short epic", State: "open"},
		{ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", State: "closed", Depth: 1},
	})

	out := m.renderRows(80, 10)
	if strings.Contains(out, "OPEN") || strings.Contains(out, "CLOSED") {
		t.Fatalf("textual status should not be rendered, got %q", out)
	}
}

func TestLongTitleStaysInsideTwoLineRow(t *testing.T) {
	m := testListModel([]row{
		{ID: "iss_1", Kind: domain.KindIssue, Title: strings.Repeat("long-title-", 20), State: "open"},
	})
	out := m.renderRows(48, 10)
	if strings.Count(out, "\n") != 1 {
		t.Fatalf("expected exactly two physical lines, got %q", out)
	}
}

func TestIssueNumberAndLabelsAppearOnFirstLineOnly(t *testing.T) {
	m := testListModel([]row{{
		ID: "iss_1", Kind: domain.KindIssue, RemoteRef: "#42", Title: "Payment",
		Status: "In progress", Labels: []string{"backend"},
	}})
	lines := strings.Split(ansi.Strip(m.renderRows(120, 5)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "#42 Payment") || !strings.Contains(lines[0], "#backend") {
		t.Fatalf("first line should show issue number, title, and label: %#v", lines)
	}
	if strings.Contains(lines[1], "In progress") || strings.Contains(lines[1], "#backend") {
		t.Fatalf("secondary line repeats status or label: %#v", lines)
	}
}

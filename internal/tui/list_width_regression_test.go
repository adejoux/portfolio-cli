package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/example/portfolio-cli/internal/domain"
)

func TestSelectedRowDoesNotExceedListWidth(t *testing.T) {
	m := Model{
		theme: themeByName("dark"),
		rows: []row{{
			ID: "iss_1", Kind: domain.KindIssue,
			Title: strings.Repeat("long-title-", 20), State: "open",
		}},
		cursor: 0,
	}
	m.styles = stylesFor(m.theme)

	const width = 52
	out := m.renderRows(width, 10)
	if strings.Count(out, "\n") != 1 {
		t.Fatalf("selected row should use exactly two lines: %q", out)
	}
	if got := lipgloss.Width(out); got > width {
		t.Fatalf("selected row width = %d, want <= %d: %q", got, width, out)
	}
}

func TestListStatusDecisionIncludesSelectionGutter(t *testing.T) {
	m := Model{
		theme: themeByName("dark"),
		rows: []row{
			{ID: "epc_1", Kind: domain.KindEpic, Title: "Epic", State: "open"},
			{ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", State: "closed", Depth: 5},
		},
	}
	m.styles = stylesFor(m.theme)

	// Statuses are conveyed by title color, so no textual badge can affect
	// width or wrapping.
	out := m.renderRows(48, 10)
	if strings.Contains(out, "OPEN") || strings.Contains(out, "CLOSED") {
		t.Fatalf("textual status should not be rendered: %q", out)
	}
}

func TestWideTerminalUsesFullListPanel(t *testing.T) {
	m := testListModel([]row{{ID: "iss_1", Kind: domain.KindIssue, Title: "Only in the list", Description: "DETAIL_MARKER"}})
	m.width = 180
	m.height = 30
	m.page = PageIssues
	out := m.render()
	if strings.Contains(out, "DETAIL_MARKER") {
		t.Fatalf("wide list still renders a permanent detail pane: %q", out)
	}
}

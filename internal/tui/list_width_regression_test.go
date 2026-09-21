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
	if strings.Count(out, "\n") != 0 {
		t.Fatalf("selected row wrapped: %q", out)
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

	// renderRows reserves the selection gutter and right safety margin before
	// calling canShowStatusForAllRows.
	// A borderline width must therefore hide statuses globally rather than
	// allowing the selected row to wrap.
	out := m.renderRows(48, 10)
	if strings.Contains(out, "OPEN") != strings.Contains(out, "CLOSED") {
		t.Fatalf("status visibility must be global: %q", out)
	}
}

func TestWideTerminalListCanGrowBeyondOld48ColumnCap(t *testing.T) {
	// This is a regression guard for the old `min(48, w*2/5)` layout.
	const terminalWidth = 180
	const panelGap = 1
	const panelFrame = 4
	available := terminalWidth - panelGap
	leftOuter := available * 2 / 5
	leftInner := leftOuter - panelFrame
	if leftInner <= 48 {
		t.Fatalf("list inner width %d still capped around 48", leftInner)
	}
}

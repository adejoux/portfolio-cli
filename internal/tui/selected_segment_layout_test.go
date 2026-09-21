package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/example/portfolio-cli/internal/domain"
)

func TestSelectedRowKeepsStatusOnSameLine(t *testing.T) {
	m := Model{
		theme: themeByName("dark"),
		rows: []row{{
			ID:    "epc_1",
			Kind:  domain.KindEpic,
			Title: "myepic",
			State: "open",
		}},
		cursor: 0,
	}
	m.styles = stylesFor(m.theme)

	const width = 70
	out := m.renderRows(width, 5)

	if strings.Count(out, "\n") != 1 {
		t.Fatalf("selected row should use exactly two lines: %q", out)
	}
	if !strings.Contains(out, "myepic") || strings.Contains(out, "OPEN") || strings.Contains(out, "CLOSED") {
		t.Fatalf("expected title without textual status on same row: %q", out)
	}
	if got := lipgloss.Width(out); got > width {
		t.Fatalf("row width %d exceeds %d: %q", got, width, out)
	}
}

func TestSelectedAndUnselectedRowsHaveSamePhysicalWidth(t *testing.T) {
	rows := []row{{
		ID:    "epc_1",
		Kind:  domain.KindEpic,
		Title: "myepic",
		State: "open",
	}}

	selected := Model{theme: themeByName("dark"), rows: rows, cursor: 0}
	selected.styles = stylesFor(selected.theme)
	unselected := Model{theme: themeByName("dark"), rows: rows, cursor: -1}
	unselected.styles = stylesFor(unselected.theme)

	const width = 70
	a := selected.renderRows(width, 5)
	b := unselected.renderRows(width, 5)

	if lipgloss.Width(a) != lipgloss.Width(b) {
		t.Fatalf("selected width %d != unselected width %d", lipgloss.Width(a), lipgloss.Width(b))
	}
}

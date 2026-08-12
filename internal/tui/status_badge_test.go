package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/example/portfolio-cli/internal/domain"
)

func TestStateBadgeContainsNoStatusIcon(t *testing.T) {
	m := Model{theme: themeByName("dark")}
	m.styles = stylesFor(m.theme)

	open := m.stateBadge("open")
	closed := m.stateBadge("closed")

	if strings.Contains(open, "●") || strings.Contains(closed, "●") || strings.Contains(closed, "✓") {
		t.Fatalf("status badges must be text-only: open=%q closed=%q", open, closed)
	}
}

func TestOpenBadgeStaysOnSamePhysicalRow(t *testing.T) {
	m := Model{
		theme: themeByName("dark"),
		rows: []row{{
			ID:    "iss_1",
			Kind:  domain.KindIssue,
			Title: "An issue with a reasonably long title",
			State: "open",
		}},
	}
	m.styles = stylesFor(m.theme)

	const width = 58
	out := m.renderRows(width, 5)
	if strings.Count(out, "\n") != 0 {
		t.Fatalf("row wrapped unexpectedly: %q", out)
	}
	if lipgloss.Width(out) > width {
		t.Fatalf("row width %d exceeds %d", lipgloss.Width(out), width)
	}
	if !strings.Contains(out, "OPEN") {
		t.Fatalf("OPEN badge missing: %q", out)
	}
}

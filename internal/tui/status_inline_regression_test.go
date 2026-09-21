package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/example/portfolio-cli/internal/domain"
)

func TestStatusBadgeAndRowRemainSingleLine(t *testing.T) {
	m := Model{
		theme: themeByName("dark"),
		rows: []row{{
			ID:    "iss_1",
			Kind:  domain.KindIssue,
			Title: "An issue title with plenty of content",
			State: "open",
		}},
	}
	m.styles = stylesFor(m.theme)

	const width = 58
	out := m.renderRows(width, 5)

	if strings.Count(out, "\n") != 0 {
		t.Fatalf("row contains a newline: %q", out)
	}
	if strings.Contains(out, "OPEN") || strings.Contains(out, "CLOSED") {
		t.Fatalf("textual status should not be rendered: %q", out)
	}
	if got := lipgloss.Width(out); got > width {
		t.Fatalf("rendered width %d > %d", got, width)
	}
}

func TestRowsKeepSafetyMarginAfterStatus(t *testing.T) {
	m := Model{
		theme: themeByName("dark"),
		rows: []row{{
			ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", State: "open",
		}},
	}
	m.styles = stylesFor(m.theme)
	out := m.renderRows(80, 5)
	if !strings.HasSuffix(out, "   ") {
		t.Fatalf("expected three-cell right safety margin: %q", out)
	}
}

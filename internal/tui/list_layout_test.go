package tui

import (
	"strings"
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestRenderRowsKeepsStatusOnSingleLine(t *testing.T) {
	m := Model{
		width:  48,
		height: 20,
		theme:  themeByName("dark"),
		rows: []row{
			{
				ID:    "iss_1",
				Kind:  domain.KindIssue,
				Title: strings.Repeat("very-long-title-", 10),
				State: "open",
			},
		},
	}
	m.styles = stylesFor(m.theme)

	out := m.renderRows(48, 5)
	if strings.Count(out, "\n") != 0 {
		t.Fatalf("expected one rendered row, got %q", out)
	}
	if !strings.Contains(out, "OPEN") {
		t.Fatalf("expected OPEN badge in wide layout, got %q", out)
	}
}

func TestRenderRowsUsesCompactStatusOnNarrowTerminal(t *testing.T) {
	m := Model{
		width:  40,
		height: 20,
		theme:  themeByName("dark"),
		rows: []row{
			{
				ID:    "iss_1",
				Kind:  domain.KindIssue,
				Title: strings.Repeat("x", 100),
				State: "open",
			},
		},
	}
	m.styles = stylesFor(m.theme)

	out := m.renderRows(40, 5)
	if strings.Count(out, "\n") != 0 {
		t.Fatalf("expected one rendered row, got %q", out)
	}
	if strings.Contains(out, "OPEN") {
		t.Fatalf("expected compact state badge in narrow layout, got %q", out)
	}
}

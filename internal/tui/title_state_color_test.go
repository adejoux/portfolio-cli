package tui

import (
	"strings"
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestListDoesNotRenderOpenClosedText(t *testing.T) {
	m := Model{
		theme: themeByName("dark"),
		rows: []row{
			{ID: "iss_1", Kind: domain.KindIssue, Title: "Open issue", State: "open"},
			{ID: "iss_2", Kind: domain.KindIssue, Title: "Closed issue", State: "closed"},
		},
	}
	m.styles = stylesFor(m.theme)

	out := m.renderRows(70, 10)
	if strings.Contains(out, " OPEN") || strings.Contains(out, " CLOSED") {
		t.Fatalf("list must not render textual state badges: %q", out)
	}
}

func TestStateTitleStyleUsesOpenAndClosedStyles(t *testing.T) {
	m := Model{theme: themeByName("dark")}
	m.styles = stylesFor(m.theme)

	open := m.stateTitleStyle("open").Render("title")
	closed := m.stateTitleStyle("closed").Render("title")
	if open == closed {
		t.Fatal("open and closed title styles should differ")
	}
}

func TestSelectedRowStillHasExactlyTwoPhysicalLines(t *testing.T) {
	m := Model{
		theme: themeByName("dark"),
		rows: []row{{
			ID: "epc_1", Kind: domain.KindEpic,
			Title: strings.Repeat("long-title-", 20),
			State: "open",
		}},
		cursor: 0,
	}
	m.styles = stylesFor(m.theme)

	out := m.renderRows(52, 5)
	if strings.Count(out, "\n") != 1 {
		t.Fatalf("selected row should use exactly two lines: %q", out)
	}
}

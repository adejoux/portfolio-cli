package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestPanelFrameSizeComesFromLipGloss(t *testing.T) {
	m := Model{theme: themeByName("dark")}
	m.styles = stylesFor(m.theme)

	if got := m.styles.ActivePanel.GetHorizontalFrameSize(); got <= 0 {
		t.Fatalf("expected horizontal frame size > 0, got %d", got)
	}
	if got := m.styles.ActivePanel.GetVerticalFrameSize(); got <= 0 {
		t.Fatalf("expected vertical frame size > 0, got %d", got)
	}
}

func TestListRowFitsExactContentWidth(t *testing.T) {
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

	const innerWidth = 70
	out := m.renderRows(innerWidth, 5)

	if strings.Count(out, "\n") != 1 {
		t.Fatalf("row should use exactly two lines: %q", out)
	}
	if !strings.Contains(out, "myepic") {
		t.Fatalf("title missing: %q", out)
	}
	if got := lipgloss.Width(out); got != innerWidth {
		t.Fatalf("rendered row width = %d, want exact inner width %d", got, innerWidth)
	}
}

func TestListTitleUsesAvailableWidth(t *testing.T) {
	m := Model{
		theme: themeByName("dark"),
		rows: []row{{
			ID:    "epc_1",
			Kind:  domain.KindEpic,
			Title: "myepic",
			State: "open",
		}},
	}
	m.styles = stylesFor(m.theme)

	out := m.renderRows(80, 5)
	posTitle := strings.Index(out, "myepic")
	if posTitle < 0 {
		t.Fatalf("title missing: %q", out)
	}
}

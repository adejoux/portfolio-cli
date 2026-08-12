package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/example/portfolio-cli/internal/domain"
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

func TestRightAlignedStatusFitsExactContentWidth(t *testing.T) {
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

	if strings.Count(out, "\n") != 0 {
		t.Fatalf("row wrapped: %q", out)
	}
	if !strings.Contains(out, "OPEN") {
		t.Fatalf("OPEN missing: %q", out)
	}
	if got := lipgloss.Width(out); got != innerWidth {
		t.Fatalf("rendered row width = %d, want exact inner width %d", got, innerWidth)
	}
}

func TestStatusStaysRightAlignedWhenThereIsPlentyOfSpace(t *testing.T) {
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
	posOpen := strings.Index(out, "OPEN")
	if posTitle < 0 || posOpen < 0 || posOpen-posTitle < 20 {
		t.Fatalf("OPEN should remain right-aligned with available space: %q", out)
	}
}

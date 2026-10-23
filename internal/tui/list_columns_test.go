package tui

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/charmbracelet/x/ansi"
)

func TestListColumnsKeepUpdatedDateAlignedWhenWeightIsNil(t *testing.T) {
	weight := 12
	updated := time.Date(2026, time.September, 22, 12, 0, 0, 0, time.UTC)
	m := Model{theme: themeByName("dark"), page: PageIssues}
	m.styles = stylesFor(m.theme)

	withoutWeight := ansi.Strip(m.rowPrimaryMetadata(row{Kind: domain.KindIssue, UpdatedAt: updated}, 120))
	withWeight := ansi.Strip(m.rowPrimaryMetadata(row{Kind: domain.KindIssue, Weight: &weight, UpdatedAt: updated}, 120))

	if !strings.Contains(withoutWeight, "—") {
		t.Fatalf("nil weight should render an em dash: %q", withoutWeight)
	}
	if !strings.Contains(withWeight, "12") {
		t.Fatalf("weight should be rendered: %q", withWeight)
	}
	date := "2026-09-22"
	if got, want := visualIndex(withoutWeight, date), visualIndex(withWeight, date); got != want {
		t.Fatalf("updated column shifted when weight is nil: nil=%d value=%d\n%q\n%q", got, want, withoutWeight, withWeight)
	}
	if got, want := utf8.RuneCountInString(withoutWeight), utf8.RuneCountInString(withWeight); got != want {
		t.Fatalf("metadata widths differ: nil=%d value=%d", got, want)
	}
}

func TestListColumnVisibilityChangesOnlyAtViewportThresholds(t *testing.T) {
	weight := 0
	row := row{Kind: domain.KindIssue, Status: "In progress", Weight: &weight, UpdatedAt: time.Now()}
	m := Model{theme: themeByName("dark")}
	m.styles = stylesFor(m.theme)

	for _, tt := range []struct {
		width int
		want  int
	}{
		{width: 61, want: 0},
		{width: 62, want: 14},
		{width: 88, want: 23},
		{width: 108, want: 36},
	} {
		if got := lipglossWidth(m.rowPrimaryMetadata(row, tt.width)); got != tt.want {
			t.Errorf("width %d: metadata width = %d, want %d", tt.width, got, tt.want)
		}
	}
}

func TestSelectedRowUsesAccentRailWithoutBackground(t *testing.T) {
	m := Model{
		theme:  themeByName("dark"),
		rows:   []row{{ID: "iss_1", Kind: domain.KindIssue, Title: "Selected issue", State: "open"}},
		cursor: 0,
	}
	m.styles = stylesFor(m.theme)

	out := m.renderRows(80, 5)
	plainLines := strings.Split(ansi.Strip(out), "\n")
	if len(plainLines) != 2 || !strings.HasPrefix(plainLines[0], "▌ ") || !strings.HasPrefix(plainLines[1], "▌ ") {
		t.Fatalf("selection rail should span both row lines: %q", out)
	}
	if strings.Contains(out, "\x1b[48;") {
		t.Fatalf("selected row should not set a background color: %q", out)
	}
	if marker := m.styles.SelectionMarker.Render("▌"); !strings.Contains(out, marker) {
		t.Fatalf("selected row does not use the accent marker: %q", out)
	}
}

func TestCompositePanelsDoNotSetBackgroundColors(t *testing.T) {
	m := Model{theme: themeByName("dark")}
	m.styles = stylesFor(m.theme)
	content := m.styles.Open.Render("styled title") + " plain text"

	for name, style := range map[string]lipgloss.Style{
		"panel":        m.styles.Panel,
		"active panel": m.styles.ActivePanel,
		"conflict box": m.styles.ConflictBox,
		"diff box":     m.styles.DiffBox,
	} {
		if out := style.Render(content); strings.Contains(out, "\x1b[48;") {
			t.Errorf("%s sets a background around nested ANSI content: %q", name, out)
		}
	}
}

func visualIndex(value, target string) int {
	index := strings.Index(value, target)
	if index < 0 {
		return -1
	}
	return utf8.RuneCountInString(value[:index])
}

func lipglossWidth(value string) int {
	return ansi.StringWidth(value)
}

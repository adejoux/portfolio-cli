package tui

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestSortedUniqueLabelsIsCaseInsensitiveAndAlphabetical(t *testing.T) {
	got := sortedUniqueLabels([]string{"Zeta", " alpha ", "zeta", "Beta", ""})
	want := []string{"alpha", "Beta", "Zeta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("labels = %#v, want %#v", got, want)
	}
}

func TestCompactLabelsShowsAllWhenTheyFitAndCountWhenTheyDoNot(t *testing.T) {
	m := Model{theme: themeByName("dark")}
	m.styles = stylesFor(m.theme)
	labels := []string{"payments", "backend", "oauth"}

	wide := ansi.Strip(m.compactLabels(labels, 80))
	for _, expected := range []string{"#backend", "#oauth", "#payments"} {
		if !strings.Contains(wide, expected) {
			t.Fatalf("wide labels do not contain %q: %q", expected, wide)
		}
	}
	if strings.Contains(wide, "+") {
		t.Fatalf("wide labels unexpectedly contain an overflow count: %q", wide)
	}

	narrow := m.compactLabels(labels, 18)
	if lipgloss.Width(narrow) > 18 {
		t.Fatalf("narrow labels width = %d, want <= 18", lipgloss.Width(narrow))
	}
	plainNarrow := ansi.Strip(narrow)
	if !strings.Contains(plainNarrow, "#backend") || !strings.Contains(plainNarrow, "+2") {
		t.Fatalf("narrow labels should keep one label and the hidden count: %q", plainNarrow)
	}
}

func TestLabelStyleNeverAddsBackgroundColor(t *testing.T) {
	for _, theme := range []string{"dark", "light"} {
		m := Model{theme: themeByName(theme)}
		m.styles = stylesFor(m.theme)
		if got := m.renderLabel("backend"); strings.Contains(got, "\x1b[48;") {
			t.Fatalf("theme %s: label sets a background color: %q", theme, got)
		}
	}
}

func TestListRowsStayTwoLinesAndUseResponsiveLabels(t *testing.T) {
	m := Model{theme: themeByName("dark"), page: PageIssues}
	m.styles = stylesFor(m.theme)
	r := row{
		ID: "iss_1", Kind: domain.KindIssue, Title: "Payment callback", Project: "api",
		Labels: []string{"payments", "backend", "oauth"},
	}

	wide := m.renderRowBlock(r, 120, true)
	if len(wide) != 2 {
		t.Fatalf("row has %d lines, want 2", len(wide))
	}
	plainWide := ansi.Strip(strings.Join(wide, "\n"))
	for _, expected := range []string{"#backend", "#oauth", "#payments"} {
		if !strings.Contains(plainWide, expected) {
			t.Fatalf("wide row does not contain %q: %q", expected, plainWide)
		}
	}

	narrow := ansi.Strip(strings.Join(m.renderRowBlock(r, 34, false), "\n"))
	if !strings.Contains(narrow, "+") {
		t.Fatalf("narrow row should report hidden labels: %q", narrow)
	}
}

func TestListLabelsStayWithTitleBeforeStatusColumns(t *testing.T) {
	weight := 5
	m := Model{theme: themeByName("dark"), page: PageIssues}
	m.styles = stylesFor(m.theme)
	r := row{
		ID: "iss_1", Kind: domain.KindIssue, Title: "Payment callback", Status: "In progress",
		Weight: &weight, UpdatedAt: time.Date(2026, time.September, 22, 12, 0, 0, 0, time.UTC),
		Project: "api", Labels: []string{"backend", "payments"},
	}

	lines := m.renderRowBlock(r, 120, false)
	primary, secondary := ansi.Strip(lines[0]), ansi.Strip(lines[1])
	labelColumn := visualIndex(primary, "#backend")
	statusColumn := visualIndex(primary, "In progress")
	if labelColumn < 0 || statusColumn < 0 || labelColumn >= statusColumn {
		t.Fatalf("labels should stay on the title line before status columns:\n%s\n%s", primary, secondary)
	}
	if strings.Contains(secondary, "#backend") || !strings.Contains(secondary, "project") {
		t.Fatalf("secondary metadata should contain the project without labels:\n%s", secondary)
	}
}

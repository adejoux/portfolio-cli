package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func helpTestModel() Model {
	return Model{styles: stylesFor(themeByName("dark")), page: PageIssues}
}

func TestKeyHintsFitWidthAndKeepPinnedHint(t *testing.T) {
	m := helpTestModel()
	hints := []keyHint{{"j/k", "navigate"}, {"enter", "details"}, {"n", "new"}, {"i", "browse import"}, {"e", "edit"}, {"/", "search"}}
	pinned := keyHint{"?", "more"}
	for width := 6; width <= 120; width++ {
		line := m.renderKeyHints(hints, &pinned, width)
		plain := ansi.Strip(line)
		if got := lipgloss.Width(line); got > width {
			t.Fatalf("width %d: rendered %d cells: %q", width, got, plain)
		}
		if width >= 6 && !strings.HasSuffix(plain, "? more") {
			t.Fatalf("width %d: pinned hint missing: %q", width, plain)
		}
		if strings.Contains(plain, "•  •") || strings.HasPrefix(plain, " •") {
			t.Fatalf("width %d: dangling separator: %q", width, plain)
		}
	}
	full := ansi.Strip(m.renderKeyHints(hints, &pinned, 200))
	if want := "j/k navigate • enter details • n new • i browse import • e edit • / search • ? more"; full != want {
		t.Fatalf("full line:\n got %q\nwant %q", full, want)
	}
	cut := ansi.Strip(m.renderKeyHints(hints, &pinned, 40))
	if !strings.Contains(cut, "…") {
		t.Fatalf("a cut line must show an ellipsis: %q", cut)
	}
}

func TestDialogTitleFillsWidthWithRule(t *testing.T) {
	m := helpTestModel()
	for _, width := range []int{5, 12, 40, 90} {
		title := m.dialogTitle("Shortcuts", width)
		if got := lipgloss.Width(title); got > width {
			t.Fatalf("width %d: title is %d cells", width, got)
		}
		if width >= 20 && (lipgloss.Width(title) != width || !strings.Contains(ansi.Strip(title), "╱")) {
			t.Fatalf("width %d: expected a ╱ rule filling the line, got %q", width, ansi.Strip(title))
		}
	}
}

func TestShortcutDialogFitsTheScreen(t *testing.T) {
	rows := []row{{ID: "issue-1", Kind: domain.KindIssue, Title: "An issue", State: "open"}}
	for _, size := range [][2]int{{60, 20}, {80, 24}, {120, 36}, {200, 50}} {
		for _, all := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d all=%v", size[0], size[1], all), func(t *testing.T) {
				m := testListModel(rows)
				m.page = PageIssues
				m.width, m.height = size[0], size[1]
				m.shortcutHelp = &shortcutHelp{All: all}
				out := m.render()
				lines := strings.Split(out, "\n")
				if len(lines) > size[1] {
					t.Fatalf("height %d > %d", len(lines), size[1])
				}
				for i, line := range lines {
					if got := lipgloss.Width(line); got > size[0] {
						t.Fatalf("line %d width %d > %d", i, got, size[0])
					}
				}
				plain := ansi.Strip(out)
				for _, want := range []string{"Shortcuts", "╱", "type to filter", "esc close"} {
					if !strings.Contains(plain, want) {
						t.Fatalf("missing %q", want)
					}
				}
			})
		}
	}
}

func TestShortcutDialogGroupsAndSearch(t *testing.T) {
	m := testListModel(nil)
	m.page = PageIssues
	m.width, m.height = 120, 40
	m.shortcutHelp = &shortcutHelp{}
	plain := ansi.Strip(m.renderShortcutHelp(120, 38))
	if n := strings.Count(plain, "General"); n != 1 {
		t.Fatalf("General group shown %d times, want 1", n)
	}
	if strings.Contains(plain, "Open selected item in GitLab") {
		t.Fatal("columns view should show actions only")
	}

	m.shortcutHelp = &shortcutHelp{Query: "gitlab"}
	plain = ansi.Strip(m.renderShortcutHelp(120, 38))
	if !strings.Contains(plain, "Open selected item in GitLab") {
		t.Fatalf("search results should include descriptions:\n%s", plain)
	}
}

func TestShortcutGroupLabel(t *testing.T) {
	for _, c := range []struct{ group, context, want string }{
		{"Navigation", "list", "Navigation"},
		{"Form", "form", "Form"},
		{"Filtering", "filters", "Filtering · filters"},
		{"General", "", "General"},
		{"Assistant", "assistant", "Assistant"},
		{"Dialog", "confirmation", "Dialog"},
		{"Actions", "details", "Actions · details"},
	} {
		if got := shortcutGroupLabel(c.group, c.context); got != c.want {
			t.Errorf("shortcutGroupLabel(%q, %q) = %q, want %q", c.group, c.context, got, c.want)
		}
	}
}

package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestShortcutDialogFitsTheScreen(t *testing.T) {
	rows := []row{{ID: "issue-1", Kind: domain.KindIssue, Title: "An issue", State: "open"}}
	for _, size := range [][2]int{{60, 20}, {80, 24}, {120, 36}, {200, 50}} {
		for _, all := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d all=%v", size[0], size[1], all), func(t *testing.T) {
				m := testListModel(rows)
				m.page = PageIssues
				m.width, m.height = size[0], size[1]
				m.shortcutHelp = newShortcutHelp()
				m.shortcutHelp.All = all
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
	m.shortcutHelp = newShortcutHelp()
	plain := ansi.Strip(m.renderShortcutHelp(120, 38))
	if n := strings.Count(plain, "General"); n != 1 {
		t.Fatalf("General group shown %d times, want 1", n)
	}
	if strings.Contains(plain, "Open selected item in GitLab") {
		t.Fatal("columns view should show actions only")
	}

	m.shortcutHelp = newShortcutHelp()
	m.shortcutHelp.Query = "gitlab"
	plain = ansi.Strip(m.renderShortcutHelp(120, 38))
	if !strings.Contains(plain, "Open selected item in GitLab") {
		t.Fatalf("search results should include descriptions:\n%s", plain)
	}
}

func TestShortcutDialogAllViewLabelsContexts(t *testing.T) {
	m := testListModel(nil)
	m.page = PageIssues
	m.width, m.height = 200, 80
	m.shortcutHelp = newShortcutHelp()
	m.shortcutHelp.All = true
	plain := ansi.Strip(m.renderShortcutHelp(200, 400))
	for _, want := range []string{"Filtering · filters", "Assistant", "Form", "Details"} {
		if !strings.Contains(plain, want) {
			t.Errorf("all view misses group %q", want)
		}
	}
	for _, unwanted := range []string{"Form · forms", "Assistant · writing assistant", "Dialog · dialogs"} {
		if strings.Contains(plain, unwanted) {
			t.Errorf("all view repeats the context in %q", unwanted)
		}
	}
}

package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestLongListKeepsFooterInsideViewport(t *testing.T) {
	rows := make([]row, 100)
	for i := range rows {
		rows[i] = row{
			ID:    fmt.Sprintf("issue-%03d", i),
			Kind:  domain.KindIssue,
			Title: strings.Repeat("Long issue title ", 8),
			State: "open",
		}
	}

	for _, size := range []struct {
		width  int
		height int
	}{{60, 20}, {80, 24}, {100, 30}, {160, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			m := testListModel(rows)
			m.page = PageIssues
			m.width = size.width
			m.height = size.height

			footer := m.renderFooter(size.width)
			if got := lipgloss.Width(footer); got > size.width {
				t.Fatalf("footer width=%d, terminal width=%d", got, size.width)
			}

			out := m.render()
			lines := strings.Split(out, "\n")
			if len(lines) > size.height {
				t.Fatalf("rendered height=%d, terminal height=%d", len(lines), size.height)
			}
			for i, line := range lines {
				if got := lipgloss.Width(line); got > size.width {
					t.Fatalf("line %d width=%d, terminal width=%d", i, got, size.width)
				}
			}
			if !strings.Contains(out, "navigate") {
				t.Fatal("footer navigation hint is missing")
			}
		})
	}
}

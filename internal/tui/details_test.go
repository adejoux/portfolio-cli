package tui

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/usercache"
)

func TestIssueDetailsRenderAllStructuredMetadata(t *testing.T) {
	root := t.TempDir()
	if err := usercache.NewStore(root).Upsert("gitlab-main", []usercache.User{
		{Username: "alice", Name: "Alice Martin"},
	}); err != nil {
		t.Fatal(err)
	}

	createdAt := time.Date(2026, time.September, 1, 8, 30, 0, 0, time.UTC)
	updatedAt := time.Date(2026, time.September, 20, 17, 45, 0, 0, time.UTC)
	weight := 8
	parent := &domain.WorkItem{ID: "epic-checkout", Kind: domain.KindEpic, Title: "Checkout"}
	dependency := &domain.WorkItem{ID: "issue-auth", Kind: domain.KindIssue, Title: "Authentication"}
	issue := &domain.WorkItem{
		ID: "issue-payment", Kind: domain.KindIssue, Title: "Payment",
		State: "open", Status: "In progress", Weight: &weight, Project: "api", Parent: parent.ID,
		Milestone: "q4", Template: "backend", Labels: []string{"payments", "backend"},
		Assignees: []string{"alice", "unknown"}, DependsOn: []string{dependency.ID},
		CreatedAt: createdAt, UpdatedAt: updatedAt,
	}

	theme := themeByName("dark")
	m := Model{
		remote: "gitlab-main", theme: theme, styles: stylesFor(theme),
		projects:   []*domain.Project{{ID: "api", Name: "Platform API"}},
		milestones: []*domain.Milestone{{ID: "q4", Title: "Q4 release"}},
		epics:      []*domain.WorkItem{parent},
		issues:     []*domain.WorkItem{dependency, issue},
	}
	m.cfg.Storage.Root = root
	m.reloadCachedAssigneeNames()
	m.rows = []row{m.workItemRow(issue, 0, false, false)}

	details := m.renderDetails(120, 80)
	for _, expected := range []string{
		"Status", "In progress",
		"Weight", "8",
		"Project", "Platform API (api)",
		"Epic", "Checkout (epic-checkout)",
		"Q4 release (q4)",
		"Template", "backend",
		"Created", formatDetailTime(createdAt),
		"Updated", formatDetailTime(updatedAt),
		"Assignees", "Alice Martin (@alice)", "@unknown",
		"Labels", "payments",
		"Depends on", "Authentication (issue-auth)",
	} {
		if !strings.Contains(details, expected) {
			t.Errorf("issue details do not contain %q:\n%s", expected, details)
		}
	}
}

func TestAssigneeDisplayLabelAcceptsStoredAtPrefix(t *testing.T) {
	m := Model{assigneeNames: map[string]string{"alice": "Alice Martin"}}
	if got := m.assigneeDisplayLabel("@Alice"); got != "Alice Martin (@Alice)" {
		t.Fatalf("label=%q", got)
	}
}

func TestDetailChipLinesRespectAvailableWidth(t *testing.T) {
	lines := detailChipLines([]string{"a-very-long-assignee", "another-assignee", "third-assignee"}, 24, func(value string) string {
		return "[" + value + "]"
	})
	if len(lines) < 2 {
		t.Fatalf("expected chips to wrap, got %#v", lines)
	}
	for _, line := range lines {
		if got := lipgloss.Width(line); got > 24 {
			t.Fatalf("line width=%d > 24: %q", got, line)
		}
	}
	if got := lipgloss.Width(detailFieldLine("Project  ", "a-very-long-project-name", 24, lipgloss.NewStyle())); got > 24 {
		t.Fatalf("field width=%d > 24", got)
	}
}

package tui

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/portfolio-cli/internal/usercache"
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
		"Assignees", "Alice Martin", "@unknown",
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
	if got := m.assigneeDisplayLabel("@Alice"); got != "Alice Martin" {
		t.Fatalf("label=%q", got)
	}
}

func TestDetailShowsCompleteGitLabURL(t *testing.T) {
	m := Model{theme: themeByName("dark"), rows: []row{{
		ID: "iss_1", Kind: domain.KindIssue, Title: "Payment",
		RemoteRef: "#42", RemoteURL: "https://gitlab.example.com/platform/api/-/issues/42",
	}}}
	m.styles = stylesFor(m.theme)
	got := m.renderDetails(120, 20)
	if !strings.Contains(got, "https://gitlab.example.com/platform/api/-/issues/42") {
		t.Fatalf("detail does not show full URL: %s", got)
	}
}

func TestMilestoneImportSchedulesIssueRefreshAfterReload(t *testing.T) {
	m := testListModel(nil)
	m.remote = "gitlab-main"
	next, cmd := m.Update(milestoneImportedMsg{id: "mil_1", title: "Release"})
	loaded := next.(Model)
	if cmd == nil || loaded.pendingMilestoneRefreshID != "mil_1" {
		t.Fatalf("milestone import did not request reload and issue refresh: %#v", loaded)
	}
	next, cmd = loaded.Update(loadedMsg{milestones: []*domain.Milestone{{ID: "mil_1", Title: "Release"}}})
	refreshed := next.(Model)
	if cmd == nil || !refreshed.busy || refreshed.pendingMilestoneRefreshID != "" {
		t.Fatalf("loaded milestone did not schedule issue refresh: %#v", refreshed)
	}
}

func TestBlockedDetailsShowCollectionReason(t *testing.T) {
	m := testListModel(nil)
	m.collectionChanges = []portfoliosync.CollectionChange{{
		ID: "epic:root::outside/app#4", Action: portfoliosync.CollectionBlocked,
		Reason:      "GitLab project \"outside/app\" is outside configured group \"platform\"",
		BlockedHint: "Configure a remote whose group_path contains \"outside/app\".",
	}}
	r := row{ID: m.collectionChanges[0].ID, Action: portfoliosync.ActionBlocked,
		CollectionAction: portfoliosync.CollectionBlocked, Title: "Unmapped issue"}
	got := m.renderBlockedDetails(r, 100, 20)
	if !strings.Contains(got, "outside configured group") || !strings.Contains(got, "How to fix") || !strings.Contains(got, "group_path") || strings.Contains(got, "Milestone dependency") {
		t.Fatalf("blocked collection does not show its cause: %s", got)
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

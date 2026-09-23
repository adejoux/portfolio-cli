package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/example/portfolio-cli/internal/domain"
)

func TestEnterOpensFullScreenDetailAtAnyWidth(t *testing.T) {
	for _, width := range []int{64, 140} {
		m := testListModel([]row{{ID: "iss_1", Kind: domain.KindIssue, Title: "Issue"}})
		m.page = PageIssues
		m.width = width

		updated, _ := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		got := updated.(Model)
		if !got.detailView {
			t.Fatalf("width %d: Enter did not open the detail view", width)
		}

		updated, _ = got.handleKey(tea.KeyPressMsg{Code: tea.KeyEscape})
		if updated.(Model).detailView {
			t.Fatalf("width %d: Escape did not return to the list", width)
		}
	}
}

func TestEpicEnterShowsDetailsAndVScopesIssues(t *testing.T) {
	epic := &domain.WorkItem{ID: "epc_1", Kind: domain.KindEpic, Title: "Checkout"}
	issue := &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Title: "Payment", Parent: epic.ID}
	m := testListModel([]row{{ID: epic.ID, Kind: domain.KindEpic, Title: epic.Title}})
	m.page = PageEpics
	m.epics = []*domain.WorkItem{epic}
	m.issues = []*domain.WorkItem{issue}
	m.expanded = map[string]bool{}
	m.viewStates = map[Page]viewState{}
	m.filters = FilterSet{}

	updated, _ := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := updated.(Model)
	if !got.detailView || got.page != PageEpics {
		t.Fatalf("Enter should open epic details, got page=%v detail=%v", got.page, got.detailView)
	}

	got.detailView = false
	updated, _ = got.handleKey(tea.KeyPressMsg{Code: 'v'})
	got = updated.(Model)
	if got.page != PageIssues || !got.filters.Has(FilterEpic, epic.ID) {
		t.Fatalf("v should open issues scoped to the epic, got page=%v filters=%#v", got.page, got.filters)
	}
}

func TestIssueRowIncludesPlanningAndOwnershipMetadata(t *testing.T) {
	weight := 5
	m := testListModel(nil)
	m.projects = []*domain.Project{{ID: "api", Name: "Platform API"}}
	m.milestones = []*domain.Milestone{{ID: "q4", Title: "Q4 release"}}
	m.epics = []*domain.WorkItem{{ID: "epc_1", Kind: domain.KindEpic, Title: "Checkout"}}
	m.assigneeNames = map[string]string{"alice": "Alice Martin"}
	r := row{
		ID: "iss_1", Kind: domain.KindIssue, Title: "Payment", Status: "In progress",
		Weight: &weight, Project: "api", Parent: "epc_1", Milestone: "q4",
		Assignees: []string{"alice"}, Labels: []string{"backend", "payments"},
	}

	metadata := m.rowSecondaryMetadata(r)
	for _, expected := range []string{"weight 5", "project Platform API", "epic Checkout", "milestone Q4 release", "Alice Martin"} {
		if !strings.Contains(metadata, expected) {
			t.Errorf("metadata does not contain %q: %s", expected, metadata)
		}
	}
	if strings.Contains(metadata, "In progress") {
		t.Fatalf("status is repeated in the secondary line: %s", metadata)
	}
}

func TestCollectionRowsExposeCountsDatesAndOwners(t *testing.T) {
	now := time.Date(2026, time.September, 21, 12, 0, 0, 0, time.UTC)
	m := testListModel(nil)
	m.remote = "gitlab"
	m.projects = []*domain.Project{{
		ID: "api", Name: "API", Owners: []string{"alice"}, UpdatedAt: now,
		GitLab: domain.ProjectGitLab{Path: "group/api"},
	}}
	m.milestones = []*domain.Milestone{{ID: "q4", Title: "Q4", StartDate: "2026-09-01", DueDate: "2026-12-15", UpdatedAt: now}}
	m.issues = []*domain.WorkItem{
		{ID: "open", Kind: domain.KindIssue, Project: "api", Milestone: "q4", State: "open"},
		{ID: "closed", Kind: domain.KindIssue, Project: "api", Milestone: "q4", State: "closed"},
	}
	m.expanded = map[string]bool{}

	project := m.projectRows()[0]
	if project.OpenCount != 1 || project.ClosedCount != 1 || len(project.Owners) != 1 || !project.UpdatedAt.Equal(now) {
		t.Fatalf("project row metadata = %#v", project)
	}
	milestone := m.milestoneRows()[0]
	if milestone.OpenCount != 1 || milestone.ClosedCount != 1 || milestone.StartDate == "" || milestone.DueDate == "" {
		t.Fatalf("milestone row metadata = %#v", milestone)
	}
}

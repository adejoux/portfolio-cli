package tui

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func issueImportEntry(project, iid string) workItemImportEntry {
	return workItemImportEntry{
		Kind:      domain.KindIssue,
		ProjectID: project,
		IID:       iid,
		Title:     "Issue " + iid,
	}
}

func TestIssueImportMultiSelectCurrent(t *testing.T) {
	m := &workItemImportModel{
		Kind:     domain.KindIssue,
		Items:    []workItemImportEntry{issueImportEntry("api", "1"), issueImportEntry("api", "2")},
		Visible:  []int{0, 1},
		Selected: map[string]bool{},
	}
	m.toggleCurrentSelection()
	if got := m.selectedCount(); got != 1 {
		t.Fatalf("selected=%d want 1", got)
	}
	if !m.Selected["api:1"] {
		t.Fatalf("expected api:1 selected: %#v", m.Selected)
	}

	m.toggleCurrentSelection()
	if got := m.selectedCount(); got != 0 {
		t.Fatalf("selected=%d want 0", got)
	}
}

func TestEpicImportMultiSelectCurrent(t *testing.T) {
	m := &workItemImportModel{
		Kind:     domain.KindEpic,
		Items:    []workItemImportEntry{{Kind: domain.KindEpic, IID: "1", Title: "Platform"}, {Kind: domain.KindEpic, IID: "2", Title: "Security"}},
		Visible:  []int{0, 1},
		Selected: map[string]bool{},
	}
	m.toggleCurrentSelection()
	if got := m.selectedCount(); got != 1 || !m.Selected["1"] {
		t.Fatalf("selected=%d map=%#v, want epic 1 selected", got, m.Selected)
	}
	m.toggleVisibleSelection()
	if got := m.selectedCount(); got != 2 {
		t.Fatalf("selected=%d want 2", got)
	}
}

func TestIssueImportSelectAllVisibleOnly(t *testing.T) {
	m := &workItemImportModel{
		Kind: domain.KindIssue,
		Items: []workItemImportEntry{
			issueImportEntry("api", "1"),
			issueImportEntry("api", "2"),
			issueImportEntry("worker", "3"),
		},
		Visible:  []int{0, 2},
		Selected: map[string]bool{},
	}
	m.toggleVisibleSelection()

	if !m.Selected["api:1"] || !m.Selected["worker:3"] {
		t.Fatalf("visible issues were not selected: %#v", m.Selected)
	}
	if m.Selected["api:2"] {
		t.Fatalf("hidden issue should not be selected: %#v", m.Selected)
	}

	m.toggleVisibleSelection()
	if len(m.Selected) != 0 {
		t.Fatalf("expected visible selection toggle to clear selections: %#v", m.Selected)
	}
}

func TestIssueImportSelectionSurvivesFilterRebuild(t *testing.T) {
	m := &workItemImportModel{
		Kind: domain.KindIssue,
		Items: []workItemImportEntry{
			{Kind: domain.KindIssue, ProjectID: "api", IID: "1", Title: "OAuth callback"},
			{Kind: domain.KindIssue, ProjectID: "api", IID: "2", Title: "Worker retry"},
		},
		Selected: map[string]bool{"api:1": true},
		Query:    "worker",
	}
	m.rebuild()

	if len(m.Visible) != 1 || m.Visible[0] != 1 {
		t.Fatalf("visible=%#v", m.Visible)
	}
	selected := m.selectedEntries()
	if len(selected) != 1 || selected[0].IID != "1" {
		t.Fatalf("selection should persist across filtering: %#v", selected)
	}
}

func TestIssueImportSelectionKeyIncludesProject(t *testing.T) {
	a := issueImportEntry("api", "42")
	b := issueImportEntry("worker", "42")
	if workItemImportKey(a) == workItemImportKey(b) {
		t.Fatalf("same IID in different projects must not collide")
	}
}

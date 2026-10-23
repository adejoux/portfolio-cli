package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

func TestIssueImportListUpdatesWithoutClosing(t *testing.T) {
	m := testListModel(nil)
	m.remote = "gitlab-main"
	m.page = PageIssues
	m.cfg.Storage.Root = t.TempDir()
	m.workItemImport = &workItemImportModel{
		Kind: domain.KindIssue,
		Items: []workItemImportEntry{
			{Kind: domain.KindIssue, IID: "42", Title: "Payment", ProjectID: "api", ProjectPath: "group/api"},
			{Kind: domain.KindIssue, IID: "43", Title: "Other", ProjectID: "api", ProjectPath: "group/api"},
		},
		Selected: map[string]bool{"api:42": true, "api:43": true},
		Facets:   importFilterState{Filters: FilterSet{FilterImported: []string{"new"}}},
	}
	m.workItemImport.rebuild()

	next, cmd := m.Update(workItemsImportedMsg{
		kind: domain.KindIssue, count: 1, failed: 1, firstID: "iss_42",
		succeeded: []string{"api:42"},
	})
	afterImport := next.(Model)
	if cmd == nil || afterImport.workItemImport == nil ||
		afterImport.workItemImport.Selected["api:42"] ||
		!afterImport.workItemImport.Selected["api:43"] {
		t.Fatalf("import browser or failed selection lost: %#v", afterImport.workItemImport)
	}

	project := &domain.Project{ID: "api", GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "group/api"}}
	issue := &domain.WorkItem{ID: "iss_42", Kind: domain.KindIssue, Project: "api",
		Remotes: map[string]domain.RemoteRef{"gitlab-main": {IID: "42"}}}
	next, _ = afterImport.Update(loadedMsg{projects: []*domain.Project{project}, issues: []*domain.WorkItem{issue}})
	loaded := next.(Model)
	if loaded.workItemImport == nil || !loaded.workItemImport.Items[0].Imported ||
		loaded.workItemImport.Items[0].LocalID != "iss_42" ||
		len(loaded.workItemImport.Visible) != 1 || loaded.workItemImport.Visible[0] != 1 {
		t.Fatalf("import list did not refresh while hiding imported item: %#v", loaded.workItemImport)
	}
}

func TestProjectAndMilestoneImportListsReconcileLoadedFiles(t *testing.T) {
	m := testListModel(nil)
	m.remote = "gitlab-main"
	m.projectImport = &projectImportModel{
		Items:  []projectImportEntry{{Remote: gitlabremote.Project{PathWithNamespace: "group/api"}}},
		Facets: importFilterState{Filters: FilterSet{FilterImported: []string{"new"}}},
	}
	m.milestoneImport = &milestoneImportModel{
		Items:  []milestoneImportEntry{{Remote: gitlabremote.Milestone{ID: 17, IID: 3}}},
		Facets: importFilterState{Filters: FilterSet{FilterImported: []string{"new"}}},
	}
	m.projects = []*domain.Project{{ID: "api", GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "group/api"}}}
	m.milestones = []*domain.Milestone{{ID: "mil_1", Remotes: map[string]domain.RemoteRef{
		"gitlab-main": {ID: "17", IID: "3"},
	}}}
	m.refreshImportBrowsers()
	if !m.projectImport.Items[0].Imported || len(m.projectImport.Visible) != 0 ||
		!m.milestoneImport.Items[0].Imported || len(m.milestoneImport.Visible) != 0 {
		t.Fatalf("project or milestone list remained stale: project=%#v milestone=%#v", m.projectImport, m.milestoneImport)
	}
}

func TestActionableShortcutTogglesAndPersistsImportFilter(t *testing.T) {
	m := testListModel(nil)
	m.workItemImport = &workItemImportModel{
		Kind: domain.KindEpic,
		Items: []workItemImportEntry{
			{Kind: domain.KindEpic, IID: "1", Imported: true, ImportState: importItemUpToDate},
			{Kind: domain.KindEpic, IID: "2"},
			{Kind: domain.KindEpic, IID: "3", Imported: true, ImportState: importItemUpdateAvailable},
		},
		Facets: importFilterState{Filters: FilterSet{}},
	}
	m.workItemImport.rebuild()
	next, _ := m.handleWorkItemImportKey(tea.KeyPressMsg{Code: 'n'})
	got := next.(Model)
	if !got.workItemImport.Facets.Filters.Has(FilterImported, "new") ||
		!got.workItemImport.Facets.Filters.Has(FilterImported, "update_available") ||
		len(got.workItemImport.Visible) != 2 ||
		!got.savedImportFilters(importFilterEpics).Has(FilterImported, "update_available") {
		t.Fatalf("actionable filter not applied or saved: %#v", got.workItemImport)
	}
	next, _ = got.handleWorkItemImportKey(tea.KeyPressMsg{Code: 'n'})
	got = next.(Model)
	if got.workItemImport.Facets.Filters.Has(FilterImported, "new") || len(got.workItemImport.Visible) != 3 {
		t.Fatalf("actionable filter did not toggle off: %#v", got.workItemImport)
	}
}

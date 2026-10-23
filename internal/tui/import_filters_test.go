package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

func TestProjectImportFacetsCombineAndKeepDynamicCounts(t *testing.T) {
	im := &projectImportModel{
		Items: []projectImportEntry{
			{Remote: gitlabremote.Project{Name: "API", PathWithNamespace: "group/platform/api"}},
			{Remote: gitlabremote.Project{Name: "Worker", PathWithNamespace: "group/platform/worker"}, Imported: true, ImportState: importItemUpToDate},
			{Remote: gitlabremote.Project{Name: "Web", PathWithNamespace: "group/product/web"}},
		},
		Facets: importFilterState{Filters: FilterSet{
			FilterImported:  []string{"new"},
			FilterNamespace: []string{"group/platform"},
		}},
	}
	im.rebuild()
	if len(im.Visible) != 1 || im.Items[im.Visible[0]].Remote.Name != "API" {
		t.Fatalf("visible projects = %#v, want API only", im.Visible)
	}

	m := Model{projectImport: im}
	options := m.importFilterOptions(importFilterProjects, FilterImported, im.Facets.Filters)
	counts := map[string]int{}
	for _, option := range options {
		counts[option.Value] = option.Count
	}
	if counts["new"] != 1 || counts["up_to_date"] != 1 {
		t.Fatalf("import-state counts = %#v, want one new and one up-to-date in namespace", counts)
	}
}

func TestImportFilterPanelSearchesLabelValues(t *testing.T) {
	im := &workItemImportModel{
		Kind: domain.KindIssue,
		Items: []workItemImportEntry{
			{Kind: domain.KindIssue, IID: "1", Labels: []string{"squad::payments"}},
			{Kind: domain.KindIssue, IID: "2", Labels: []string{"squad::identity"}},
		},
		Facets: importFilterState{Panel: &filterPanel{Draft: FilterSet{}, Facet: 4}},
	}
	m := Model{workItemImport: im}
	updated, _ := m.handleImportFilterKey(tea.KeyPressMsg{Code: '/'})
	got := updated.(Model)
	updated, _ = got.handleImportFilterKey(tea.KeyPressMsg{Code: 'p', Text: "p"})
	got = updated.(Model)
	updated, _ = got.handleImportFilterKey(tea.KeyPressMsg{Code: 'a', Text: "a"})
	got = updated.(Model)
	options := cachedFilterPanelOptions(got.workItemImport.Facets.Panel, func() []filterOption {
		return got.importFilterOptions(importFilterIssues, FilterLabel, got.workItemImport.Facets.Panel.Draft)
	})
	if len(options) != 1 || options[0].Value != "squad::payments" {
		t.Fatalf("searched import labels=%#v", options)
	}
}

func TestIssueImportFacetsPreserveHiddenSelections(t *testing.T) {
	now := time.Now()
	im := &workItemImportModel{
		Kind: domain.KindIssue,
		Items: []workItemImportEntry{
			{Kind: domain.KindIssue, ProjectID: "api", Project: "API", ProjectPath: "group/platform/api", IID: "1", Title: "Open", State: "opened", CreatedAt: now.Add(-24 * time.Hour)},
			{Kind: domain.KindIssue, ProjectID: "api", Project: "API", ProjectPath: "group/platform/api", IID: "2", Title: "Closed", State: "closed", CreatedAt: now.Add(-40 * 24 * time.Hour)},
		},
		Selected: map[string]bool{"api:2": true},
		Facets: importFilterState{Filters: FilterSet{
			FilterByState: []string{"opened"},
			FilterAge:     []string{"last-7-days"},
		}},
	}
	im.rebuild()
	if len(im.Visible) != 1 || im.Items[im.Visible[0]].IID != "1" {
		t.Fatalf("visible issues = %#v, want issue 1 only", im.Visible)
	}
	if im.selectedCount() != 1 || im.selectedVisibleCount() != 0 {
		t.Fatalf("selection counts = %d total, %d visible", im.selectedCount(), im.selectedVisibleCount())
	}
}

func TestMilestoneImportFacetsIncludeImportedAndDueBuckets(t *testing.T) {
	now := time.Now().UTC()
	tomorrow := now.Add(24 * time.Hour).Format("2006-01-02")
	overdue := now.Add(-24 * time.Hour).Format("2006-01-02")
	im := &milestoneImportModel{
		Items: []milestoneImportEntry{
			{Remote: gitlabremote.Milestone{IID: 1, Title: "Next", State: "active", DueDate: tomorrow}},
			{Remote: gitlabremote.Milestone{IID: 2, Title: "Old", State: "closed", DueDate: overdue}, Imported: true, ImportState: importItemUpToDate},
		},
		Facets: importFilterState{Filters: FilterSet{
			FilterImported: []string{"up_to_date"},
			FilterDue:      []string{"overdue"},
		}},
	}
	im.rebuild()
	if len(im.Visible) != 1 || im.Items[im.Visible[0]].Remote.IID != 2 {
		t.Fatalf("visible milestones = %#v, want imported overdue milestone", im.Visible)
	}
}

func TestImportSearchRanksConsecutiveMatches(t *testing.T) {
	projects := &projectImportModel{
		Items: []projectImportEntry{
			{Remote: gitlabremote.Project{Name: "A product labels and templates"}},
			{Remote: gitlabremote.Project{Name: "Z platform API"}},
		},
		Query: "plat",
	}
	projects.rebuild()
	if len(projects.Visible) != 2 || projects.Visible[0] != 1 {
		t.Fatalf("project import order = %#v", projects.Visible)
	}

	milestones := &milestoneImportModel{
		Items: []milestoneImportEntry{
			{Remote: gitlabremote.Milestone{Title: "A product labels and templates"}},
			{Remote: gitlabremote.Milestone{Title: "Z platform API"}},
		},
		Query: "plat",
	}
	milestones.rebuild()
	if len(milestones.Visible) != 2 || milestones.Visible[0] != 1 {
		t.Fatalf("milestone import order = %#v", milestones.Visible)
	}
}

func TestImportFilterAutoPaginationStopsAfterBudget(t *testing.T) {
	im := &workItemImportModel{
		Kind:              domain.KindIssue,
		Items:             []workItemImportEntry{{Kind: domain.KindIssue, ProjectID: "api", IID: "1", State: "closed"}},
		HasNextPage:       true,
		EndCursor:         "2",
		AutoLoadRemaining: 1,
		Facets: importFilterState{Filters: FilterSet{
			FilterByState: []string{"opened"},
		}},
	}
	im.rebuild()
	m := Model{workItemImport: im}

	updatedModel, cmd := m.Update(workItemImportListMsg{
		kind:        domain.KindIssue,
		appendPage:  true,
		items:       []workItemImportEntry{{Kind: domain.KindIssue, ProjectID: "api", IID: "2", State: "closed"}},
		hasNextPage: true,
		endCursor:   "3",
	})
	updated := updatedModel.(Model)
	if cmd == nil || !updated.workItemImport.LoadingMore {
		t.Fatal("expected another page to be scheduled while the auto-load budget remains")
	}
	if updated.workItemImport.AutoLoadRemaining != 0 {
		t.Fatalf("auto-load budget = %d, want 0", updated.workItemImport.AutoLoadRemaining)
	}
}

func TestImportFiltersPersistIndependentlyByImporter(t *testing.T) {
	m := Model{importFilters: map[importFilterKind]FilterSet{}}
	m.rememberImportFilters(importFilterIssues, FilterSet{FilterByState: []string{"opened"}})
	m.rememberImportFilters(importFilterProjects, FilterSet{FilterNamespace: []string{"group/platform"}})

	issues := m.savedImportFilters(importFilterIssues)
	projects := m.savedImportFilters(importFilterProjects)
	if !issues.Has(FilterByState, "opened") || projects.Has(FilterByState, "opened") {
		t.Fatalf("import filters leaked between importers: issues=%#v projects=%#v", issues, projects)
	}
	if !projects.Has(FilterNamespace, "group/platform") {
		t.Fatalf("project filters were not restored: %#v", projects)
	}
}

func TestImportFilterMatchingCountUsesDraftFilters(t *testing.T) {
	m := Model{projectImport: &projectImportModel{Items: []projectImportEntry{
		{Remote: gitlabremote.Project{Name: "API", PathWithNamespace: "group/api"}},
		{Remote: gitlabremote.Project{Name: "Web", PathWithNamespace: "group/web"}, Imported: true},
	}}}
	got := m.importMatchingCount(importFilterProjects, FilterSet{FilterImported: []string{"new"}})
	if got != 1 {
		t.Fatalf("draft matching count=%d, want 1", got)
	}
}

func TestWorkItemImportReportsUnmappedProjects(t *testing.T) {
	m := Model{}
	updatedModel, _ := m.Update(workItemImportListMsg{
		kind:            domain.KindIssue,
		items:           []workItemImportEntry{{Kind: domain.KindIssue, IID: "1", Title: "Mapped"}},
		skippedUnmapped: 3,
	})
	updated := updatedModel.(Model)
	if updated.workItemImport.SkippedUnmapped != 3 {
		t.Fatalf("skipped unmapped=%d, want 3", updated.workItemImport.SkippedUnmapped)
	}
	if !strings.Contains(updated.status, "3 skipped") {
		t.Fatalf("status=%q", updated.status)
	}
}

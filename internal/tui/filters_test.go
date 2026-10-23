package tui

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/charmbracelet/x/ansi"
)

func TestFilterPanelCanBeClosed(t *testing.T) {
	tests := []struct {
		name string
		key  rune
	}{
		{name: "cancel", key: tea.KeyEscape},
		{name: "apply", key: tea.KeyEnter},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{
				page:        PageIssues,
				filters:     FilterSet{},
				filterPanel: &filterPanel{Draft: FilterSet{FilterByState: []string{"open"}}},
			}
			updated, _ := m.handleKey(tea.KeyPressMsg{Code: tt.key})
			got := updated.(Model)
			if got.filterPanel != nil {
				t.Fatal("filter panel remained open")
			}
			if tt.name == "apply" && !got.filters.Has(FilterByState, "open") {
				t.Fatalf("applied filters = %#v", got.filters)
			}
			if tt.name == "cancel" && got.filters.Active() {
				t.Fatalf("cancel changed filters to %#v", got.filters)
			}
		})
	}
}

func TestFilterPanelCachesOptionsWhileMoving(t *testing.T) {
	panel := &filterPanel{}
	loads := 0
	load := func() []filterOption {
		loads++
		return []filterOption{{Value: "backend", Label: "backend"}, {Value: "frontend", Label: "frontend"}}
	}
	if got := cachedFilterPanelOptions(panel, load); len(got) != 2 {
		t.Fatalf("options=%#v", got)
	}
	panel.Option++
	_ = cachedFilterPanelOptions(panel, load)
	if loads != 1 {
		t.Fatalf("options loaded %d times while moving, want once", loads)
	}
	panel.invalidateOptions()
	_ = cachedFilterPanelOptions(panel, load)
	if loads != 2 {
		t.Fatalf("options loaded %d times after invalidation, want twice", loads)
	}
}

func TestFilterPanelSearchesValuesFuzzily(t *testing.T) {
	panel := &filterPanel{Query: "paym"}
	options := cachedFilterPanelOptions(panel, func() []filterOption {
		return []filterOption{
			{Value: "squad::payments", Label: "squad::payments"},
			{Value: "squad::identity", Label: "squad::identity"},
		}
	})
	if len(options) != 1 || options[0].Value != "squad::payments" {
		t.Fatalf("searched options=%#v", options)
	}
}

func TestFilterPanelSlashStartsValueSearch(t *testing.T) {
	m := Model{
		page:        PageIssues,
		filterPanel: &filterPanel{Draft: FilterSet{}, Facet: 5},
	}
	updated, _ := m.handleKey(tea.KeyPressMsg{Code: '/'})
	got := updated.(Model)
	if !got.filterPanel.Searching {
		t.Fatal("slash did not start filter value search")
	}
	updated, _ = got.handleKey(tea.KeyPressMsg{Code: 'p', Text: "p"})
	got = updated.(Model)
	if got.filterPanel.Query != "p" {
		t.Fatalf("query=%q, want p", got.filterPanel.Query)
	}
}

func TestStructuredFiltersUseANDForLabelsAndORForOtherFacets(t *testing.T) {
	m := Model{
		projects: []*domain.Project{{ID: "api", Name: "API"}, {ID: "worker", Name: "Worker"}},
	}
	rows := []row{
		{ID: "one", Kind: domain.KindIssue, Project: "api", Labels: []string{"backend", "oauth"}},
		{ID: "two", Kind: domain.KindIssue, Project: "worker", Labels: []string{"backend"}},
		{ID: "three", Kind: domain.KindIssue, Project: "web", Labels: []string{"frontend", "oauth"}},
	}
	filters := FilterSet{
		FilterProject: []string{"api", "worker"},
		FilterLabel:   []string{"backend", "oauth"},
	}
	got := m.filterRows(rows, filters, "")
	if len(got) != 1 || got[0].ID != "one" {
		t.Fatalf("filtered rows = %#v, want only one", got)
	}
}

func TestStructuredFiltersCanUseORForLabels(t *testing.T) {
	m := Model{filterModes: FilterModes{FilterLabel: FilterMatchAny}}
	rows := []row{
		{ID: "one", Kind: domain.KindIssue, Labels: []string{"backend"}},
		{ID: "two", Kind: domain.KindIssue, Labels: []string{"oauth"}},
		{ID: "three", Kind: domain.KindIssue, Labels: []string{"frontend"}},
	}
	filters := FilterSet{FilterLabel: []string{"backend", "oauth"}}
	got := m.filterRows(rows, filters, "")
	if len(got) != 2 || got[0].ID != "one" || got[1].ID != "two" {
		t.Fatalf("filtered rows = %#v, want backend or oauth", got)
	}
}

func TestFilterPanelTogglesLabelMatchMode(t *testing.T) {
	m := Model{
		page: PageIssues,
		filterPanel: &filterPanel{
			Draft: FilterSet{},
			Modes: FilterModes{},
			Facet: 5,
		},
	}
	updated, _ := m.handleKey(tea.KeyPressMsg{Code: 'o'})
	got := updated.(Model)
	if mode := filterMode(got.filterPanel.Modes, FilterLabel); mode != FilterMatchAny {
		t.Fatalf("label mode = %q, want %q", mode, FilterMatchAny)
	}
	updated, _ = got.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	got = updated.(Model)
	if mode := filterMode(got.filterModes, FilterLabel); mode != FilterMatchAny {
		t.Fatalf("applied label mode = %q, want %q", mode, FilterMatchAny)
	}
}

func TestEpicFilterIncludesNestedEpicIssues(t *testing.T) {
	parent := &domain.WorkItem{ID: "parent", Kind: domain.KindEpic, Title: "Parent"}
	child := &domain.WorkItem{ID: "child", Kind: domain.KindEpic, Title: "Child", Parent: "parent"}
	m := Model{
		page:   PageIssues,
		epics:  []*domain.WorkItem{parent, child},
		issues: []*domain.WorkItem{{ID: "nested", Kind: domain.KindIssue, Parent: "child"}, {ID: "other", Kind: domain.KindIssue}},
	}
	filters := FilterSet{FilterEpic: []string{"parent"}}
	got := m.filterRows(m.issueRows(), filters, "")
	if len(got) != 1 || got[0].ID != "nested" {
		t.Fatalf("filtered rows = %#v, want nested issue", got)
	}
}

func TestHierarchicalFilteringKeepsParentContext(t *testing.T) {
	m := Model{page: PagePortfolio}
	rows := []row{
		{ID: "epic", Kind: domain.KindEpic, Title: "Parent", Depth: 0},
		{ID: "issue", Kind: domain.KindIssue, Title: "OAuth callback", Depth: 1},
		{ID: "other", Kind: domain.KindIssue, Title: "Unrelated", Depth: 1},
	}
	got := m.filterRows(rows, FilterSet{}, "oauth")
	if len(got) != 2 || got[0].ID != "epic" || got[1].ID != "issue" {
		t.Fatalf("context rows = %#v", got)
	}
}

func TestFilterOptionsRespectOtherFacets(t *testing.T) {
	m := Model{
		page: PageIssues,
		issues: []*domain.WorkItem{
			{ID: "one", Kind: domain.KindIssue, State: "open", Project: "api", Labels: []string{"backend"}},
			{ID: "two", Kind: domain.KindIssue, State: "closed", Project: "api", Labels: []string{"backend"}},
			{ID: "three", Kind: domain.KindIssue, State: "open", Project: "web", Labels: []string{"frontend"}},
		},
	}
	options := m.filterOptions(FilterProject, FilterSet{FilterByState: []string{"open"}})
	counts := map[string]int{}
	for _, option := range options {
		counts[option.Value] = option.Count
	}
	if counts["api"] != 1 || counts["web"] != 1 {
		t.Fatalf("project facet counts = %#v", counts)
	}
}

func TestLabelFilterOptionsListWholeVocabularyAlphabetically(t *testing.T) {
	m := Model{
		page:  PageIssues,
		query: "oauth",
		issues: []*domain.WorkItem{
			{ID: "one", Kind: domain.KindIssue, Title: "OAuth callback", State: "open", Labels: []string{"Zeta"}},
			{ID: "two", Kind: domain.KindIssue, Title: "Database", State: "closed", Labels: []string{"alpha"}},
		},
		epics: []*domain.WorkItem{
			{ID: "epic", Kind: domain.KindEpic, Labels: []string{"beta", "zeta"}},
		},
		projects: []*domain.Project{
			{ID: "api", Defaults: domain.ProjectDefaults{Labels: []string{"Gamma"}}},
		},
	}
	options := m.filterOptions(FilterLabel, FilterSet{FilterByState: []string{"open"}})
	got := make([]string, 0, len(options))
	counts := map[string]int{}
	for _, option := range options {
		got = append(got, option.Label)
		counts[strings.ToLower(option.Value)] = option.Count
	}
	want := []string{"alpha", "beta", "Gamma", "zeta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("label options = %#v, want %#v", got, want)
	}
	if counts["zeta"] != 1 || counts["alpha"] != 0 || counts["beta"] != 0 || counts["gamma"] != 0 {
		t.Fatalf("contextual label counts = %#v", counts)
	}
}

func TestAssigneeFilterOptionsIncludeUsersOutsideCurrentResults(t *testing.T) {
	m := Model{
		page: PageIssues, query: "oauth",
		issues: []*domain.WorkItem{
			{ID: "one", Kind: domain.KindIssue, Title: "OAuth", Assignees: []string{"alice"}},
			{ID: "two", Kind: domain.KindIssue, Title: "Database", Assignees: []string{"bob"}},
		},
		projects:      []*domain.Project{{ID: "api", Owners: []string{"carol"}}},
		assigneeNames: map[string]string{"alice": "Alice", "bob": "Bob"},
	}
	options := m.filterOptions(FilterAssignee, FilterSet{})
	counts := map[string]int{}
	for _, option := range options {
		counts[option.Value] = option.Count
	}
	if counts["alice"] != 1 || counts["bob"] != 0 || counts["carol"] != 0 {
		t.Fatalf("assignee options = %#v", options)
	}
}

func TestFilterOptionsExposeEntityAliases(t *testing.T) {
	m := Model{
		page:          PageIssues,
		theme:         themeByName("dark"),
		assigneeNames: map[string]string{"alice": "Alice Martin"},
		projects:      []*domain.Project{{ID: "api", Name: "Platform API"}},
		epics:         []*domain.WorkItem{{ID: "epc_1", Slug: "checkout-modernization", Kind: domain.KindEpic, Title: "Checkout"}},
		milestones:    []*domain.Milestone{{ID: "mil_1", Slug: "q4-2026", Title: "Q4 release"}},
		issues: []*domain.WorkItem{{
			ID: "iss_1", Kind: domain.KindIssue, Project: "api", Parent: "epc_1", Milestone: "mil_1", Assignees: []string{"alice"},
		}},
	}
	m.styles = stylesFor(m.theme)

	for _, tt := range []struct {
		key   FilterKey
		label string
		alias string
	}{
		{FilterProject, "Platform API", "api"},
		{FilterEpic, "Checkout", "checkout-modernization"},
		{FilterMilestone, "Q4 release", "q4-2026"},
		{FilterAssignee, "Alice Martin", ""},
	} {
		options := m.filterOptions(tt.key, FilterSet{})
		if len(options) != 1 || options[0].Label != tt.label || options[0].Alias != tt.alias {
			t.Errorf("%s options = %#v, want label %q alias %q", tt.key, options, tt.label, tt.alias)
		}
	}

	m.filterPanel = &filterPanel{Draft: FilterSet{}, Modes: FilterModes{}, Facet: 2}
	panel := ansi.Strip(m.renderFilterPanel(80, 20))
	if !strings.Contains(panel, "Platform API") || !strings.Contains(panel, "api") {
		t.Fatalf("project filter does not render its alias: %q", panel)
	}
}

func TestBoardAppliesStructuredAndTextFilters(t *testing.T) {
	m := Model{
		page:       PageBoard,
		milestones: []*domain.Milestone{{ID: "m1", Title: "Q4"}},
		filters:    FilterSet{FilterLabel: []string{"backend"}},
		query:      "oauth",
		issues: []*domain.WorkItem{
			{ID: "one", Kind: domain.KindIssue, Title: "OAuth callback", Milestone: "m1", Status: "To do", Labels: []string{"backend"}},
			{ID: "two", Kind: domain.KindIssue, Title: "OAuth UI", Milestone: "m1", Status: "To do", Labels: []string{"frontend"}},
			{ID: "three", Kind: domain.KindIssue, Title: "Database", Milestone: "m1", Status: "To do", Labels: []string{"backend"}},
		},
	}
	cols := m.boardColumns()
	for _, col := range cols {
		if col.Name == "To do" {
			if len(col.Items) != 1 || col.Items[0].ID != "one" {
				t.Fatalf("board items = %#v", col.Items)
			}
			return
		}
	}
	t.Fatal("To do column not found")
}

func TestSwitchPageRestoresStructuredFilters(t *testing.T) {
	m := Model{
		page:        PageIssues,
		filters:     FilterSet{FilterProject: []string{"api"}},
		filterModes: FilterModes{FilterLabel: FilterMatchAny},
		viewStates:  map[Page]viewState{},
		expanded:    map[string]bool{},
	}
	m.switchPage(PageEpics)
	m.filters = FilterSet{FilterByState: []string{"open"}}
	m.switchPage(PageIssues)
	if !m.filters.Has(FilterProject, "api") || m.filters.Has(FilterByState, "open") {
		t.Fatalf("restored filters = %#v", m.filters)
	}
	if mode := filterMode(m.filterModes, FilterLabel); mode != FilterMatchAny {
		t.Fatalf("restored label mode = %q, want %q", mode, FilterMatchAny)
	}
}

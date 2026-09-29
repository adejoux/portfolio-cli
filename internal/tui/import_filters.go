package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/example/portfolio-cli/internal/domain"
)

type importFilterKind string

const (
	importFilterProjects   importFilterKind = "projects"
	importFilterIssues     importFilterKind = "issues"
	importFilterEpics      importFilterKind = "epics"
	importFilterMilestones importFilterKind = "milestones"
)

type importFilterState struct {
	Filters FilterSet
	Panel   *filterPanel
}

func importFiltersForKind(kind importFilterKind) []filterDefinition {
	switch kind {
	case importFilterProjects:
		return []filterDefinition{{FilterImported, "Import state"}, {FilterNamespace, "Namespace"}}
	case importFilterIssues:
		return []filterDefinition{{FilterImported, "Import state"}, {FilterByState, "State"}, {FilterProject, "Project"}, {FilterNamespace, "Namespace"}, {FilterLabel, "Labels"}, {FilterAge, "Age"}}
	case importFilterEpics:
		return []filterDefinition{{FilterImported, "Import state"}, {FilterByState, "State"}, {FilterAge, "Age"}}
	case importFilterMilestones:
		return []filterDefinition{{FilterImported, "Import state"}, {FilterByState, "State"}, {FilterDue, "Due"}}
	default:
		return nil
	}
}

func importFilterTitle(kind importFilterKind) string {
	switch kind {
	case importFilterProjects:
		return "Projects"
	case importFilterIssues:
		return "Issues"
	case importFilterEpics:
		return "Epics"
	case importFilterMilestones:
		return "Milestones"
	default:
		return "Import"
	}
}

func importStateValue(state importItemState, imported bool) string {
	return string(effectiveImportState(state, imported))
}

func namespaceForPath(path string) string {
	path = strings.Trim(strings.TrimSpace(path), "/")
	if slash := strings.LastIndex(path, "/"); slash >= 0 {
		return normalizeFilterValue(path[:slash])
	}
	return emptyFilterValue
}

func ageFilterValue(createdAt, now time.Time) string {
	if createdAt.IsZero() {
		return emptyFilterValue
	}
	age := now.Sub(createdAt)
	switch {
	case age <= 7*24*time.Hour:
		return "last-7-days"
	case age <= 30*24*time.Hour:
		return "last-30-days"
	case age <= 90*24*time.Hour:
		return "last-90-days"
	default:
		return "older"
	}
}

func dueFilterValue(raw string, now time.Time) string {
	if strings.TrimSpace(raw) == "" {
		return emptyFilterValue
	}
	due, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return emptyFilterValue
	}
	today, _ := time.Parse("2006-01-02", now.UTC().Format("2006-01-02"))
	days := int(due.Sub(today).Hours() / 24)
	switch {
	case days < 0:
		return "overdue"
	case days <= 7:
		return "next-7-days"
	case days <= 30:
		return "next-30-days"
	default:
		return "later"
	}
}

func projectImportFilterValues(entry projectImportEntry, key FilterKey) []string {
	switch key {
	case FilterImported:
		return []string{importStateValue(entry.ImportState, entry.Imported)}
	case FilterNamespace:
		return []string{namespaceForPath(entry.Remote.PathWithNamespace)}
	default:
		return nil
	}
}

func workItemImportFilterValues(entry workItemImportEntry, key FilterKey, now time.Time) []string {
	switch key {
	case FilterImported:
		return []string{importStateValue(entry.ImportState, entry.Imported)}
	case FilterByState:
		return []string{normalizeFilterValue(entry.State)}
	case FilterProject:
		project := entry.ProjectPath
		if strings.TrimSpace(project) == "" {
			project = entry.Project
		}
		return []string{normalizeFilterValue(project)}
	case FilterNamespace:
		return []string{namespaceForPath(entry.ProjectPath)}
	case FilterAge:
		return []string{ageFilterValue(entry.CreatedAt, now)}
	case FilterLabel:
		values := make([]string, 0, len(entry.Labels))
		for _, label := range entry.Labels {
			values = append(values, normalizeFilterValue(label))
		}
		return values
	default:
		return nil
	}
}

func milestoneImportFilterValues(entry milestoneImportEntry, key FilterKey, now time.Time) []string {
	switch key {
	case FilterImported:
		return []string{importStateValue(entry.ImportState, entry.Imported)}
	case FilterByState:
		return []string{normalizeFilterValue(entry.Remote.State)}
	case FilterDue:
		return []string{dueFilterValue(entry.Remote.DueDate, now)}
	default:
		return nil
	}
}

func importItemMatchesFilters(filters FilterSet, except FilterKey, values func(FilterKey) []string) bool {
	for key, selected := range filters {
		if key == except || len(selected) == 0 {
			continue
		}
		available := values(key)
		if key == FilterLabel {
			for _, expected := range selected {
				if !containsString(available, expected) {
					return false
				}
			}
			continue
		}
		matched := false
		for _, expected := range selected {
			if containsString(available, expected) {
				matched = true
				break
			}
			if key == FilterImported && expected == "imported" &&
				(containsString(available, string(importItemUpdateAvailable)) || containsString(available, string(importItemUpToDate))) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func projectImportMatchesQuery(entry projectImportEntry, query string) bool {
	_, matched := projectImportSearchScore(entry, query)
	return matched
}

func projectImportSearchScore(entry projectImportEntry, query string) (int, bool) {
	return fuzzyScoreFields(query,
		fuzzyField{Value: entry.Remote.Name, Weight: 3},
		fuzzyField{Value: entry.Remote.Path, Weight: 2},
		fuzzyField{Value: entry.Remote.PathWithNamespace, Weight: 2},
	)
}

func workItemImportMatchesQuery(entry workItemImportEntry, query string) bool {
	_, matched := workItemImportSearchScore(entry, query)
	return matched
}

func workItemImportSearchScore(entry workItemImportEntry, query string) (int, bool) {
	return fuzzyScoreFields(query,
		fuzzyField{Value: entry.Title, Weight: 3},
		fuzzyField{Value: entry.IID, Weight: 2},
		fuzzyField{Value: entry.Project, Weight: 2},
		fuzzyField{Value: entry.ProjectID, Weight: 2},
		fuzzyField{Value: entry.ProjectPath, Weight: 2},
		fuzzyField{Value: entry.State, Weight: 1},
		fuzzyField{Value: strings.Join(entry.Labels, " "), Weight: 1},
	)
}

func milestoneImportMatchesQuery(entry milestoneImportEntry, query string) bool {
	_, matched := milestoneImportSearchScore(entry, query)
	return matched
}

func milestoneImportSearchScore(entry milestoneImportEntry, query string) (int, bool) {
	return fuzzyScoreFields(query,
		fuzzyField{Value: entry.Remote.Title, Weight: 3},
		fuzzyField{Value: fmt.Sprint(entry.Remote.IID), Weight: 2},
		fuzzyField{Value: entry.Remote.State, Weight: 1},
		fuzzyField{Value: entry.Remote.DueDate, Weight: 1},
	)
}

func projectImportUpdatedAt(entry projectImportEntry) time.Time {
	return entry.Remote.LastActivityAt
}

func workItemImportUpdatedAt(entry workItemImportEntry) time.Time {
	if !entry.UpdatedAt.IsZero() {
		return entry.UpdatedAt
	}
	return entry.CreatedAt
}

func milestoneImportUpdatedAt(entry milestoneImportEntry) time.Time {
	updated, _ := time.Parse(time.RFC3339, entry.Remote.UpdatedAt)
	return updated
}

func (m Model) activeImportFilterState() (*importFilterState, importFilterKind) {
	if m.projectImport != nil {
		return &m.projectImport.Facets, importFilterProjects
	}
	if m.workItemImport != nil {
		if m.workItemImport.Kind == domain.KindEpic {
			return &m.workItemImport.Facets, importFilterEpics
		}
		return &m.workItemImport.Facets, importFilterIssues
	}
	if m.milestoneImport != nil {
		return &m.milestoneImport.Facets, importFilterMilestones
	}
	return nil, ""
}

func (m Model) savedImportFilters(kind importFilterKind) FilterSet {
	if m.importFilters == nil || m.importFilters[kind] == nil {
		return FilterSet{}
	}
	return m.importFilters[kind].Clone()
}

func (m *Model) rememberImportFilters(kind importFilterKind, filters FilterSet) {
	if m.importFilters == nil {
		m.importFilters = map[importFilterKind]FilterSet{}
	}
	m.importFilters[kind] = filters.Clone()
}

func (m Model) importItemCount(kind importFilterKind) int {
	switch kind {
	case importFilterProjects:
		return len(m.projectImport.Items)
	case importFilterIssues, importFilterEpics:
		return len(m.workItemImport.Items)
	case importFilterMilestones:
		return len(m.milestoneImport.Items)
	default:
		return 0
	}
}

func (m Model) importVisibleCount(kind importFilterKind) int {
	switch kind {
	case importFilterProjects:
		return len(m.projectImport.Visible)
	case importFilterIssues, importFilterEpics:
		return len(m.workItemImport.Visible)
	case importFilterMilestones:
		return len(m.milestoneImport.Visible)
	default:
		return 0
	}
}

func (m Model) importMatchingCount(kind importFilterKind, filters FilterSet) int {
	now := time.Now()
	count := 0
	for index := 0; index < m.importItemCount(kind); index++ {
		if m.importItemMatches(kind, index, filters, "", now) {
			count++
		}
	}
	return count
}

func (m Model) importItemMatches(kind importFilterKind, index int, filters FilterSet, except FilterKey, now time.Time) bool {
	switch kind {
	case importFilterProjects:
		entry := m.projectImport.Items[index]
		return projectImportMatchesQuery(entry, m.projectImport.Query) && importItemMatchesFilters(filters, except, func(key FilterKey) []string {
			return projectImportFilterValues(entry, key)
		})
	case importFilterIssues, importFilterEpics:
		entry := m.workItemImport.Items[index]
		return workItemImportMatchesQuery(entry, m.workItemImport.Query) && importItemMatchesFilters(filters, except, func(key FilterKey) []string {
			return workItemImportFilterValues(entry, key, now)
		})
	case importFilterMilestones:
		entry := m.milestoneImport.Items[index]
		return milestoneImportMatchesQuery(entry, m.milestoneImport.Query) && importItemMatchesFilters(filters, except, func(key FilterKey) []string {
			return milestoneImportFilterValues(entry, key, now)
		})
	default:
		return false
	}
}

func (m Model) importFilterValues(kind importFilterKind, index int, key FilterKey, now time.Time) []string {
	switch kind {
	case importFilterProjects:
		return projectImportFilterValues(m.projectImport.Items[index], key)
	case importFilterIssues, importFilterEpics:
		return workItemImportFilterValues(m.workItemImport.Items[index], key, now)
	case importFilterMilestones:
		return milestoneImportFilterValues(m.milestoneImport.Items[index], key, now)
	default:
		return nil
	}
}

func (m Model) importFilterOptions(kind importFilterKind, key FilterKey, draft FilterSet) []filterOption {
	now := time.Now()
	counts := map[string]int{}
	for index := 0; index < m.importItemCount(kind); index++ {
		if !m.importItemMatches(kind, index, draft, key, now) {
			continue
		}
		for _, value := range uniqueStrings(m.importFilterValues(kind, index, key, now)) {
			counts[value]++
		}
	}
	for _, selected := range draft[key] {
		if _, ok := counts[selected]; !ok {
			counts[selected] = 0
		}
	}
	options := make([]filterOption, 0, len(counts))
	for value, count := range counts {
		options = append(options, filterOption{Value: value, Label: importFilterValueLabel(key, value), Count: count})
	}
	sort.SliceStable(options, func(i, j int) bool {
		if options[i].Count != options[j].Count {
			return options[i].Count > options[j].Count
		}
		return strings.ToLower(options[i].Label) < strings.ToLower(options[j].Label)
	})
	return options
}

func importFilterValueLabel(key FilterKey, value string) string {
	if value == emptyFilterValue {
		if key == FilterDue {
			return "No due date"
		}
		if key == FilterAge {
			return "Unknown date"
		}
		return "(none)"
	}
	labels := map[string]string{
		"new":              "New",
		"imported":         "Already imported",
		"update_available": "Update available",
		"up_to_date":       "Up to date",
		"blocked":          "Blocked",
		"last-7-days":      "Last 7 days",
		"last-30-days":     "Last 30 days",
		"last-90-days":     "Last 90 days",
		"older":            "Older",
		"overdue":          "Overdue",
		"next-7-days":      "Next 7 days",
		"next-30-days":     "Next 30 days",
		"later":            "Later",
	}
	if label := labels[value]; label != "" {
		return label
	}
	return value
}

func importFilterSummary(kind importFilterKind, filters FilterSet) string {
	parts := []string{}
	for _, definition := range importFiltersForKind(kind) {
		values := filters[definition.Key]
		if len(values) == 0 {
			continue
		}
		labels := make([]string, 0, len(values))
		for _, value := range values {
			labels = append(labels, importFilterValueLabel(definition.Key, value))
		}
		separator := ","
		if definition.Key == FilterLabel {
			separator = "+"
		}
		parts = append(parts, strings.ToLower(definition.Label)+"="+strings.Join(labels, separator))
	}
	return strings.Join(parts, " · ")
}

func (m Model) renderImportFilterPanel(kind importFilterKind, width, height int) string {
	state, activeKind := m.activeImportFilterState()
	definitions := importFiltersForKind(kind)
	if state == nil || activeKind != kind || state.Panel == nil || len(definitions) == 0 {
		return ""
	}
	panel := state.Panel
	panel.Facet = min(max(0, panel.Facet), len(definitions)-1)
	definition := definitions[panel.Facet]
	options := cachedFilterPanelOptions(panel, func() []filterOption {
		return m.importFilterOptions(kind, definition.Key, panel.Draft)
	})
	if len(options) > 0 {
		panel.Option = min(max(0, panel.Option), len(options)-1)
	} else {
		panel.Option = 0
	}

	lines := []string{m.styles.Title.Render("Filters · Import " + importFilterTitle(kind))}
	facets := make([]string, 0, len(definitions))
	for index, current := range definitions {
		label := current.Label
		if count := len(panel.Draft[current.Key]); count > 0 {
			label += fmt.Sprintf(" (%d)", count)
		}
		if index == panel.Facet {
			label = m.styles.ActiveTab.Render(label)
		} else {
			label = m.styles.Tab.Render(label)
		}
		facets = append(facets, label)
	}
	lines = append(lines, truncateANSI(strings.Join(facets, " "), width), "")
	search := "Search values: /"
	if panel.Query != "" {
		search = "Search values: " + panel.Query
	}
	if panel.Searching {
		search += "_"
		lines = append(lines, m.styles.Search.Render(truncate(search, width)))
	} else {
		lines = append(lines, m.styles.Muted.Render(truncate(search, width)))
	}
	if summary := importFilterSummary(kind, panel.Draft); summary != "" {
		lines = append(lines, m.styles.Muted.Render("Active: "+truncate(summary, max(10, width-8))), "")
	}

	reserved := len(lines) + 5
	listHeight := max(1, height-reserved)
	if len(options) == 0 {
		message := "No values available with the other filters."
		if panel.Query != "" {
			message = "No values match the search."
		}
		lines = append(lines, m.styles.Muted.Render(message))
	} else {
		start := 0
		if panel.Option >= listHeight {
			start = panel.Option - listHeight + 1
		}
		end := min(len(options), start+listHeight)
		for index := start; index < end; index++ {
			option := options[index]
			mark := "[ ]"
			if panel.Draft.Has(definition.Key, option.Value) {
				mark = "[✓]"
			}
			line := fmt.Sprintf("%s %-*s %d", mark, max(8, width-12), truncate(option.Label, max(8, width-12)), option.Count)
			if index == panel.Option {
				line = m.renderSelectedLine(line, max(10, width-2))
			}
			lines = append(lines, line)
		}
	}
	counts := fmt.Sprintf("Loaded: %d · Matching: %d", m.importItemCount(kind), m.importMatchingCount(kind, panel.Draft))
	if kind == importFilterIssues && m.workItemImport != nil {
		counts += fmt.Sprintf(" · Selected: %d (%d visible)", m.workItemImport.selectedCount(), m.workItemImport.selectedVisibleCount())
	}
	footer := m.styles.FooterKey.Render("h/l") + " facet  " + m.styles.FooterKey.Render("j/k") + " value  " + m.styles.FooterKey.Render("/") + " search  " + m.styles.FooterKey.Render("space") + " toggle  " + m.styles.FooterKey.Render("enter") + " apply  " + m.styles.FooterKey.Render("x/c") + " clear  " + m.styles.FooterKey.Render("?") + " help  " + m.styles.FooterKey.Render("esc") + " cancel"
	lines = append(lines, "", m.styles.Muted.Render(counts), truncateANSI(footer, width))
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
}

func (m Model) handleImportFilterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	state, kind := m.activeImportFilterState()
	if state == nil || state.Panel == nil {
		return m, nil
	}
	definitions := importFiltersForKind(kind)
	if len(definitions) == 0 {
		state.Panel = nil
		return m, nil
	}
	panel := state.Panel
	if handleFilterPanelSearch(panel, msg) {
		options := cachedFilterPanelOptions(panel, func() []filterOption {
			definition := definitions[panel.Facet]
			return m.importFilterOptions(kind, definition.Key, panel.Draft)
		})
		panel.Option = min(panel.Option, max(0, len(options)-1))
		state.Panel = panel
		return m, nil
	}
	switch msg.String() {
	case "esc":
		state.Panel = nil
		m.status = "Filters unchanged"
		return m, nil
	case "enter":
		state.Filters = panel.Draft.Clone()
		state.Panel = nil
		m.resetImportCursor(kind)
		m.rebuildImport(kind)
		m.rememberImportFilters(kind, state.Filters)
		if summary := importFilterSummary(kind, state.Filters); summary != "" {
			m.status = "Filters: " + summary
		} else {
			m.status = "Filters cleared"
		}
		if (kind == importFilterIssues || kind == importFilterEpics) && len(m.workItemImport.Visible) == 0 && m.workItemImport.HasNextPage && !m.workItemImport.LoadingMore {
			m.workItemImport.LoadingMore = true
			m.workItemImport.AutoLoadRemaining = 2
			m.status = "No loaded match; loading more GitLab work items…"
			return m, m.listRecentWorkItemsPageCmd(m.workItemImport.Kind, m.workItemImport.EndCursor, true)
		}
		return m, nil
	case "h", "left":
		panel.Facet = (panel.Facet - 1 + len(definitions)) % len(definitions)
		panel.resetFacet()
	case "l", "right", "tab":
		panel.Facet = (panel.Facet + 1) % len(definitions)
		panel.resetFacet()
	case "j", "down":
		options := cachedFilterPanelOptions(panel, func() []filterOption {
			return m.importFilterOptions(kind, definitions[panel.Facet].Key, panel.Draft)
		})
		if len(options) > 0 {
			panel.Option = min(panel.Option+1, len(options)-1)
		}
	case "k", "up":
		panel.Option = max(0, panel.Option-1)
	case " ", "space":
		definition := definitions[panel.Facet]
		options := cachedFilterPanelOptions(panel, func() []filterOption {
			return m.importFilterOptions(kind, definition.Key, panel.Draft)
		})
		if panel.Option >= 0 && panel.Option < len(options) {
			panel.Draft.Toggle(definition.Key, options[panel.Option].Value)
			panel.invalidateOptions()
			options = cachedFilterPanelOptions(panel, func() []filterOption {
				return m.importFilterOptions(kind, definition.Key, panel.Draft)
			})
			panel.Option = min(panel.Option, max(0, len(options)-1))
		}
	case "x":
		delete(panel.Draft, definitions[panel.Facet].Key)
		panel.Option = 0
		panel.invalidateOptions()
	case "c":
		panel.Draft = FilterSet{}
		panel.Option = 0
		panel.invalidateOptions()
	}
	state.Panel = panel
	return m, nil
}

func (m *Model) rebuildImport(kind importFilterKind) {
	switch kind {
	case importFilterProjects:
		m.projectImport.rebuild()
	case importFilterIssues, importFilterEpics:
		m.workItemImport.rebuild()
	case importFilterMilestones:
		m.milestoneImport.rebuild()
	}
}

func (m *Model) toggleUnimportedImport(kind importFilterKind) tea.Cmd {
	state, activeKind := m.activeImportFilterState()
	if state == nil || activeKind != kind {
		return nil
	}
	actionable := state.Filters[FilterImported]
	if len(actionable) == 2 && containsString(actionable, string(importItemNew)) && containsString(actionable, string(importItemUpdateAvailable)) {
		delete(state.Filters, FilterImported)
		m.status = "Showing all import states"
	} else {
		if state.Filters == nil {
			state.Filters = FilterSet{}
		}
		state.Filters[FilterImported] = []string{string(importItemNew), string(importItemUpdateAvailable)}
		m.status = "Showing actionable items only"
	}
	m.resetImportCursor(kind)
	m.rebuildImport(kind)
	m.rememberImportFilters(kind, state.Filters)
	if (kind == importFilterIssues || kind == importFilterEpics) &&
		len(m.workItemImport.Visible) == 0 && m.workItemImport.HasNextPage && !m.workItemImport.LoadingMore {
		m.workItemImport.LoadingMore = true
		m.workItemImport.AutoLoadRemaining = 2
		return m.listRecentWorkItemsPageCmd(m.workItemImport.Kind, m.workItemImport.EndCursor, true)
	}
	return nil
}

func (m *Model) resetImportCursor(kind importFilterKind) {
	switch kind {
	case importFilterProjects:
		m.projectImport.Cursor = 0
	case importFilterIssues, importFilterEpics:
		m.workItemImport.Cursor = 0
	case importFilterMilestones:
		m.milestoneImport.Cursor = 0
	}
}

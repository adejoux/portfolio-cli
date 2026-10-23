package tui

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

type FilterKey string

const (
	FilterByState   FilterKey = "state"
	FilterStatus    FilterKey = "status"
	FilterProject   FilterKey = "project"
	FilterEpic      FilterKey = "epic"
	FilterMilestone FilterKey = "milestone"
	FilterLabel     FilterKey = "label"
	FilterAssignee  FilterKey = "assignee"
	FilterKind      FilterKey = "kind"
	FilterRemote    FilterKey = "remote"
	FilterAction    FilterKey = "action"
	FilterField     FilterKey = "field"
	FilterImported  FilterKey = "imported"
	FilterNamespace FilterKey = "namespace"
	FilterAge       FilterKey = "age"
	FilterDue       FilterKey = "due"
)

const emptyFilterValue = "__none__"

type FilterSet map[FilterKey][]string

type FilterMatchMode string

const (
	FilterMatchAny FilterMatchMode = "any"
	FilterMatchAll FilterMatchMode = "all"
)

type FilterModes map[FilterKey]FilterMatchMode

func (m FilterModes) Clone() FilterModes {
	clone := FilterModes{}
	for key, mode := range m {
		clone[key] = mode
	}
	return clone
}

func defaultFilterMode(key FilterKey) FilterMatchMode {
	if key == FilterLabel {
		return FilterMatchAll
	}
	return FilterMatchAny
}

func filterMode(modes FilterModes, key FilterKey) FilterMatchMode {
	if mode := modes[key]; mode == FilterMatchAll || mode == FilterMatchAny {
		return mode
	}
	return defaultFilterMode(key)
}

func supportsFilterMode(key FilterKey) bool {
	return key == FilterLabel
}

func (s FilterSet) Clone() FilterSet {
	clone := FilterSet{}
	for key, values := range s {
		clone[key] = append([]string(nil), values...)
	}
	return clone
}

func (s FilterSet) Active() bool {
	for _, values := range s {
		if len(values) > 0 {
			return true
		}
	}
	return false
}

func (s FilterSet) Toggle(key FilterKey, value string) {
	values := s[key]
	for i, current := range values {
		if current == value {
			s[key] = append(values[:i], values[i+1:]...)
			if len(s[key]) == 0 {
				delete(s, key)
			}
			return
		}
	}
	s[key] = append(values, value)
}

func (s FilterSet) Has(key FilterKey, value string) bool {
	for _, current := range s[key] {
		if current == value {
			return true
		}
	}
	return false
}

type filterDefinition struct {
	Key   FilterKey
	Label string
}

type filterOption struct {
	Value string
	Label string
	Alias string
	Count int
}

type filterPanel struct {
	Draft           FilterSet
	Modes           FilterModes
	Facet           int
	Option          int
	Query           string
	Searching       bool
	CachedOptions   []filterOption
	FilteredOptions []filterOption
	OptionsReady    bool
	FilteredQuery   string
}

func (p *filterPanel) invalidateOptions() {
	p.CachedOptions = nil
	p.FilteredOptions = nil
	p.OptionsReady = false
	p.FilteredQuery = ""
}

func (p *filterPanel) resetFacet() {
	p.Option = 0
	p.Query = ""
	p.Searching = false
	p.invalidateOptions()
}

func cachedFilterPanelOptions(panel *filterPanel, load func() []filterOption) []filterOption {
	if !panel.OptionsReady {
		panel.CachedOptions = load()
		panel.OptionsReady = true
		panel.FilteredQuery = "\x00"
	}
	query := strings.TrimSpace(panel.Query)
	if panel.FilteredQuery == query {
		return panel.FilteredOptions
	}
	panel.FilteredQuery = query
	if query == "" {
		panel.FilteredOptions = panel.CachedOptions
		return panel.FilteredOptions
	}
	type scoredOption struct {
		option filterOption
		score  int
	}
	scored := make([]scoredOption, 0, len(panel.CachedOptions))
	for _, option := range panel.CachedOptions {
		score, matched := fuzzyScoreFields(query,
			fuzzyField{Value: option.Label, Weight: 3},
			fuzzyField{Value: option.Value, Weight: 2},
			fuzzyField{Value: option.Alias, Weight: 1},
		)
		if matched {
			scored = append(scored, scoredOption{option: option, score: score})
		}
	}
	sort.SliceStable(scored, func(i, j int) bool { return scored[i].score > scored[j].score })
	panel.FilteredOptions = make([]filterOption, 0, len(scored))
	for _, result := range scored {
		panel.FilteredOptions = append(panel.FilteredOptions, result.option)
	}
	return panel.FilteredOptions
}

func handleFilterPanelSearch(panel *filterPanel, msg tea.KeyPressMsg) bool {
	key := msg.String()
	if !panel.Searching {
		if key == "/" {
			panel.Searching = true
			panel.Option = 0
			return true
		}
		if key == "esc" && panel.Query != "" {
			panel.Query = ""
			panel.Option = 0
			return true
		}
		return false
	}
	switch key {
	case "esc", "enter":
		panel.Searching = false
	case "up":
		panel.Option = max(0, panel.Option-1)
	case "down":
		panel.Option++
	case "backspace":
		if len(panel.Query) > 0 {
			_, size := utf8.DecodeLastRuneInString(panel.Query)
			panel.Query = panel.Query[:len(panel.Query)-size]
			panel.Option = 0
		}
	case "ctrl+u":
		panel.Query = ""
		panel.Option = 0
	default:
		if text := msg.Key().Text; text != "" {
			panel.Query += text
			panel.Option = 0
		}
	}
	return true
}

func filtersForPage(page Page) []filterDefinition {
	switch page {
	case PagePortfolio:
		return []filterDefinition{{FilterKind, "Kind"}, {FilterByState, "State"}, {FilterStatus, "Status"}, {FilterProject, "Project"}, {FilterEpic, "Epic"}, {FilterMilestone, "Milestone"}, {FilterLabel, "Labels"}, {FilterAssignee, "Assignees"}, {FilterRemote, "Remote"}}
	case PageEpics:
		return []filterDefinition{{FilterByState, "State"}, {FilterEpic, "Parent / subtree"}, {FilterMilestone, "Milestone"}, {FilterLabel, "Labels"}, {FilterAssignee, "Assignees"}, {FilterRemote, "Remote"}}
	case PageIssues:
		return []filterDefinition{{FilterByState, "State"}, {FilterStatus, "Status"}, {FilterProject, "Project"}, {FilterEpic, "Epic subtree"}, {FilterMilestone, "Milestone"}, {FilterLabel, "Labels"}, {FilterAssignee, "Assignees"}, {FilterRemote, "Remote"}}
	case PageMilestones:
		return []filterDefinition{{FilterByState, "State"}, {FilterRemote, "Remote"}}
	case PageProjects:
		return []filterDefinition{{FilterRemote, "Remote"}, {FilterLabel, "Default labels"}, {FilterAssignee, "Default assignees"}}
	case PageSync:
		return []filterDefinition{{FilterAction, "Action"}, {FilterKind, "Kind"}, {FilterByState, "State"}, {FilterProject, "Project"}, {FilterField, "Changed field"}}
	case PageBoard:
		return []filterDefinition{{FilterByState, "State"}, {FilterStatus, "Status"}, {FilterProject, "Project"}, {FilterEpic, "Epic subtree"}, {FilterMilestone, "Milestone"}, {FilterLabel, "Labels"}, {FilterAssignee, "Assignees"}, {FilterRemote, "Remote"}}
	default:
		return nil
	}
}

func (m Model) pageName(page Page) string {
	names := map[Page]string{PagePortfolio: "Portfolio", PageEpics: "Epics", PageIssues: "Issues", PageMilestones: "Milestones", PageProjects: "Projects", PageSync: "Sync", PageBoard: "Board"}
	return names[page]
}

func (m Model) currentEpicFilter() string {
	if len(m.filters[FilterEpic]) == 1 {
		return m.filters[FilterEpic][0]
	}
	return ""
}

func (m Model) filterValueLabel(key FilterKey, value string) string {
	if value == emptyFilterValue {
		return "(none)"
	}
	switch key {
	case FilterProject:
		if project := m.findProject(value); project != nil {
			return project.Name
		}
	case FilterEpic:
		if epic := m.findWorkItem(value); epic != nil {
			return epic.Title
		}
	case FilterMilestone:
		if milestone := m.findMilestone(value); milestone != nil {
			return milestone.Title
		}
	case FilterAssignee:
		if name := strings.TrimSpace(m.assigneeNames[strings.ToLower(value)]); name != "" {
			return name
		}
	case FilterRemote:
		if value == "mapped" {
			return "Mapped"
		}
		if value == "unmapped" {
			return "Unmapped"
		}
	case FilterKind:
		return strings.ToUpper(value[:1]) + value[1:]
	}
	return value
}

func (m Model) filterValueAlias(key FilterKey, value string) string {
	if value == emptyFilterValue {
		return ""
	}
	alias := ""
	switch key {
	case FilterProject:
		if project := m.findProject(value); project != nil {
			alias = project.ID
		}
	case FilterEpic:
		if epic := m.findWorkItem(value); epic != nil {
			alias = strings.TrimSpace(epic.Slug)
			if alias == "" {
				alias = epic.ID
			}
		}
	case FilterMilestone:
		if milestone := m.findMilestone(value); milestone != nil {
			alias = strings.TrimSpace(milestone.Slug)
			if alias == "" {
				alias = milestone.ID
			}
		}
	}
	if strings.EqualFold(strings.TrimSpace(alias), strings.TrimSpace(m.filterValueLabel(key, value))) {
		return ""
	}
	return alias
}

func normalizeFilterValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return emptyFilterValue
	}
	return value
}

func (m Model) filterValuesForRow(r row, key FilterKey) []string {
	values := []string{}
	switch key {
	case FilterByState:
		values = []string{normalizeFilterValue(r.State)}
	case FilterStatus:
		values = []string{normalizeFilterValue(r.Status)}
	case FilterProject:
		values = []string{normalizeFilterValue(r.Project)}
	case FilterEpic:
		if r.Kind == domain.KindEpic {
			values = append(values, r.ID)
		}
		parent := r.Parent
		seen := map[string]bool{}
		for parent != "" && !seen[parent] {
			seen[parent] = true
			values = append(values, parent)
			epic := m.findWorkItem(parent)
			if epic == nil || epic.Kind != domain.KindEpic {
				break
			}
			parent = epic.Parent
		}
		if len(values) == 0 {
			values = []string{emptyFilterValue}
		}
	case FilterMilestone:
		value := r.Milestone
		if id := milestoneIDForRef(m.milestones, value); id != "" {
			value = id
		}
		values = []string{normalizeFilterValue(value)}
	case FilterLabel:
		values = append(values, r.Labels...)
	case FilterAssignee:
		values = append(values, r.Assignees...)
	case FilterKind:
		values = []string{normalizeFilterValue(string(r.Kind))}
	case FilterRemote:
		if strings.TrimSpace(r.RemoteRef) == "" && strings.TrimSpace(r.RemoteURL) == "" {
			values = []string{"unmapped"}
		} else {
			values = []string{"mapped"}
		}
	case FilterAction:
		values = []string{normalizeFilterValue(string(r.Action))}
	case FilterField:
		values = append(values, r.Fields...)
	}
	for i := range values {
		values[i] = normalizeFilterValue(values[i])
	}
	return uniqueStrings(values)
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if strings.EqualFold(value, target) {
			return true
		}
	}
	return false
}

func (m Model) rowMatchesFilters(r row, filters FilterSet, except FilterKey) bool {
	return m.rowMatchesFiltersWithModes(r, filters, m.filterModes, except)
}

func (m Model) rowMatchesFiltersWithModes(r row, filters FilterSet, modes FilterModes, except FilterKey) bool {
	for key, selected := range filters {
		if key == except || len(selected) == 0 {
			continue
		}
		values := m.filterValuesForRow(r, key)
		if filterMode(modes, key) == FilterMatchAll {
			for _, expected := range selected {
				if !containsString(values, expected) {
					return false
				}
			}
			continue
		}
		matched := false
		for _, expected := range selected {
			if containsString(values, expected) {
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

func rowMatchesQuery(r row, query string) bool {
	_, matched := rowSearchScore(r, query)
	return matched
}

func rowSearchScore(r row, query string) (int, bool) {
	fields := []fuzzyField{
		fuzzyField{Value: r.Title, Weight: 3},
		fuzzyField{Value: r.ID, Weight: 2},
		fuzzyField{Value: r.RemoteRef, Weight: 2},
		fuzzyField{Value: r.Project, Weight: 2},
		fuzzyField{Value: r.Parent, Weight: 2},
		fuzzyField{Value: r.Milestone, Weight: 2},
		fuzzyField{Value: r.Status, Weight: 1},
		fuzzyField{Value: r.State, Weight: 1},
		fuzzyField{Value: r.Description, Weight: 1},
	}
	for _, value := range r.Labels {
		fields = append(fields, fuzzyField{Value: value, Weight: 2})
	}
	for _, value := range r.Assignees {
		fields = append(fields, fuzzyField{Value: value, Weight: 2})
	}
	for _, value := range r.Fields {
		fields = append(fields, fuzzyField{Value: value, Weight: 1})
	}
	return fuzzyScoreFields(query, fields...)
}

func (m Model) filterRows(rows []row, filters FilterSet, query string) []row {
	if !filters.Active() && strings.TrimSpace(query) == "" {
		return rows
	}
	contextual := m.page == PagePortfolio || m.page == PageEpics || m.page == PageMilestones || m.page == PageProjects
	keep := make([]bool, len(rows))
	scores := make([]int, len(rows))
	stack := []int{}
	for i, r := range rows {
		for len(stack) > r.Depth {
			stack = stack[:len(stack)-1]
		}
		score, queryMatch := rowSearchScore(r, query)
		if m.rowMatchesFilters(r, filters, "") && queryMatch {
			keep[i] = true
			scores[i] = score
			if contextual {
				for _, ancestor := range stack {
					keep[ancestor] = true
				}
			}
		}
		if contextual {
			stack = append(stack, i)
		}
	}
	type scoredRow struct {
		row   row
		score int
	}
	matched := make([]scoredRow, 0, len(rows))
	for i, r := range rows {
		if keep[i] {
			matched = append(matched, scoredRow{row: r, score: scores[i]})
		}
	}
	if !contextual && strings.TrimSpace(query) != "" {
		sort.SliceStable(matched, func(i, j int) bool {
			if matched[i].score != matched[j].score {
				return matched[i].score > matched[j].score
			}
			return rowUpdatedBefore(matched[i].row, matched[j].row)
		})
	}
	if contextual && strings.TrimSpace(query) != "" {
		// Rank sibling subtrees by their best match while keeping every child
		// below its parent. A flat sort would break the hierarchy.
		var rankSiblings func([]scoredRow) []scoredRow
		rankSiblings = func(rows []scoredRow) []scoredRow {
			type subtree struct {
				rows  []scoredRow
				score int
			}
			groups := []subtree{}
			for i := 0; i < len(rows); {
				j := i + 1
				for j < len(rows) && rows[j].row.Depth > rows[i].row.Depth {
					j++
				}
				children := rankSiblings(rows[i+1 : j])
				group := subtree{rows: append([]scoredRow{rows[i]}, children...), score: rows[i].score}
				for _, child := range children {
					if child.score > group.score {
						group.score = child.score
					}
				}
				groups = append(groups, group)
				i = j
			}
			sort.SliceStable(groups, func(i, j int) bool { return groups[i].score > groups[j].score })
			out := make([]scoredRow, 0, len(rows))
			for _, group := range groups {
				out = append(out, group.rows...)
			}
			return out
		}
		matched = rankSiblings(matched)
	}
	out := make([]row, 0, len(matched))
	for _, match := range matched {
		out = append(out, match.row)
	}
	return out
}

func rowUpdatedBefore(a, b row) bool {
	if !a.UpdatedAt.Equal(b.UpdatedAt) {
		if a.UpdatedAt.IsZero() {
			return false
		}
		if b.UpdatedAt.IsZero() {
			return true
		}
		return a.UpdatedAt.After(b.UpdatedAt)
	}
	return strings.ToLower(a.Title) < strings.ToLower(b.Title)
}

func (m Model) rowsForFilterOptions() []row {
	switch m.page {
	case PagePortfolio:
		return m.portfolioRows()
	case PageEpics:
		return m.epicRows()
	case PageIssues:
		return m.issueRows()
	case PageMilestones:
		return m.milestoneRows()
	case PageProjects:
		return m.projectRows()
	case PageSync:
		return m.syncRows()
	case PageBoard:
		items := m.boardItems()
		rows := make([]row, 0, len(items))
		for _, item := range items {
			rows = append(rows, m.workItemRow(item, 0, false, false))
		}
		return rows
	default:
		return nil
	}
}

func (m Model) filterOptions(key FilterKey, draft FilterSet, modes ...FilterModes) []filterOption {
	activeModes := m.filterModes
	if len(modes) > 0 {
		activeModes = modes[0]
	}
	if key == FilterLabel {
		return m.labelFilterOptions(draft, activeModes)
	}
	if key == FilterAssignee {
		return m.assigneeFilterOptions(draft, activeModes)
	}
	counts := map[string]int{}
	for _, r := range m.rowsForFilterOptions() {
		if !m.rowMatchesFiltersWithModes(r, draft, activeModes, key) || !rowMatchesQuery(r, m.query) {
			continue
		}
		for _, value := range m.filterValuesForRow(r, key) {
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
		options = append(options, filterOption{Value: value, Label: m.filterValueLabel(key, value), Alias: m.filterValueAlias(key, value), Count: count})
	}
	sort.SliceStable(options, func(i, j int) bool {
		if options[i].Count != options[j].Count {
			return options[i].Count > options[j].Count
		}
		return strings.ToLower(options[i].Label) < strings.ToLower(options[j].Label)
	})
	return options
}

func (m Model) assigneeFilterOptions(draft FilterSet, modes FilterModes) []filterOption {
	values := map[string]string{}
	add := func(value string) {
		value = strings.TrimSpace(strings.TrimPrefix(value, "@"))
		if value != "" {
			key := strings.ToLower(value)
			if _, exists := values[key]; !exists {
				values[key] = value
			}
		}
	}
	for _, value := range draft[FilterAssignee] {
		add(value)
	}
	for _, option := range m.localAssigneeCandidates() {
		add(option.Value)
	}
	counts := map[string]int{}
	for _, r := range m.rowsForFilterOptions() {
		if !m.rowMatchesFiltersWithModes(r, draft, modes, FilterAssignee) || !rowMatchesQuery(r, m.query) {
			continue
		}
		seen := map[string]bool{}
		for _, value := range m.filterValuesForRow(r, FilterAssignee) {
			key := strings.ToLower(strings.TrimPrefix(value, "@"))
			if !seen[key] {
				seen[key] = true
				add(value)
				counts[key]++
			}
		}
	}
	options := make([]filterOption, 0, len(values))
	for key, value := range values {
		options = append(options, filterOption{Value: value, Label: m.filterValueLabel(FilterAssignee, value), Count: counts[key]})
	}
	sort.SliceStable(options, func(i, j int) bool {
		return strings.ToLower(options[i].Label) < strings.ToLower(options[j].Label)
	})
	return options
}

func (m Model) labelFilterOptions(draft FilterSet, modes FilterModes) []filterOption {
	values := map[string]string{}
	add := func(value string, selected bool) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		key := strings.ToLower(value)
		if _, exists := values[key]; !exists || selected {
			values[key] = value
		}
	}

	// Keep selected spelling stable, then complete the facet from the whole local
	// vocabulary rather than only the rows left by other filters or search.
	for _, value := range draft[FilterLabel] {
		add(value, true)
	}
	for _, value := range m.localLabelCandidates() {
		add(value, false)
	}

	counts := map[string]int{}
	for _, r := range m.rowsForFilterOptions() {
		if !m.rowMatchesFiltersWithModes(r, draft, modes, FilterLabel) || !rowMatchesQuery(r, m.query) {
			continue
		}
		seen := map[string]bool{}
		for _, value := range m.filterValuesForRow(r, FilterLabel) {
			key := strings.ToLower(value)
			if seen[key] {
				continue
			}
			seen[key] = true
			add(value, false)
			counts[key]++
		}
	}

	options := make([]filterOption, 0, len(values))
	for key, value := range values {
		options = append(options, filterOption{Value: value, Label: m.filterValueLabel(FilterLabel, value), Count: counts[key]})
	}
	sort.SliceStable(options, func(i, j int) bool {
		return strings.ToLower(options[i].Label) < strings.ToLower(options[j].Label)
	})
	return options
}

func (m Model) filterSummary(filters FilterSet) string {
	return m.filterSummaryWithModes(filters, m.filterModes)
}

func (m Model) filterSummaryWithModes(filters FilterSet, modes FilterModes) string {
	parts := []string{}
	for _, definition := range filtersForPage(m.page) {
		values := filters[definition.Key]
		if len(values) == 0 {
			continue
		}
		labels := make([]string, 0, len(values))
		for _, value := range values {
			labels = append(labels, m.filterValueLabel(definition.Key, value))
		}
		separator := ","
		if supportsFilterMode(definition.Key) {
			if filterMode(modes, definition.Key) == FilterMatchAll {
				separator = "+"
			} else {
				separator = "|"
			}
		}
		parts = append(parts, strings.ToLower(definition.Label)+"="+strings.Join(labels, separator))
	}
	return strings.Join(parts, " · ")
}

func (m Model) renderFilterPanel(width, height int) string {
	panel := m.filterPanel
	definitions := filtersForPage(m.page)
	if panel == nil || len(definitions) == 0 {
		return ""
	}
	panel.Facet = min(max(0, panel.Facet), len(definitions)-1)
	definition := definitions[panel.Facet]
	options := cachedFilterPanelOptions(panel, func() []filterOption {
		return m.filterOptions(definition.Key, panel.Draft, panel.Modes)
	})
	if len(options) > 0 {
		panel.Option = min(max(0, panel.Option), len(options)-1)
	} else {
		panel.Option = 0
	}

	lines := []string{m.styles.Title.Render("Filters · " + m.pageName(m.page))}
	facets := make([]string, 0, len(definitions))
	for i, current := range definitions {
		label := current.Label
		if count := len(panel.Draft[current.Key]); count > 0 {
			label += fmt.Sprintf(" (%d)", count)
		}
		if i == panel.Facet {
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
	if supportsFilterMode(definition.Key) {
		mode := strings.ToUpper(string(filterMode(panel.Modes, definition.Key)))
		lines = append(lines, m.styles.Muted.Render("Match selected labels: ")+m.styles.ActiveTab.Render(mode)+m.styles.Muted.Render("  [o] change"), "")
	}
	if summary := m.filterSummaryWithModes(panel.Draft, panel.Modes); summary != "" {
		lines = append(lines, m.styles.Muted.Render("Active: "+truncate(summary, max(10, width-8))), "")
	}

	listHeight := max(1, height-len(lines)-3)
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
		for i := start; i < end; i++ {
			option := options[i]
			mark := "[ ]"
			if panel.Draft.Has(definition.Key, option.Value) {
				mark = "[✓]"
			}
			labelWidth := max(8, width-12)
			label := truncate(option.Label, labelWidth)
			if definition.Key == FilterLabel {
				label = truncateANSI(m.renderLabel(option.Label), labelWidth)
			} else if option.Alias != "" {
				aliasWidth := min(lipgloss.Width(option.Alias), max(3, labelWidth/2))
				nameWidth := max(1, labelWidth-aliasWidth-3)
				alias := m.styles.Muted.Render(truncate(option.Alias, aliasWidth))
				label = padToWidth(truncate(option.Label, nameWidth), nameWidth) + m.styles.Muted.Render(" · ") + alias
			}
			line := mark + " " + padToWidth(label, labelWidth) + fmt.Sprintf(" %d", option.Count)
			if i == panel.Option {
				line = m.renderSelectedLine(line, max(10, width-2))
			}
			lines = append(lines, line)
		}
	}
	footer := m.styles.FooterKey.Render("h/l") + " facet  " + m.styles.FooterKey.Render("j/k") + " value  " + m.styles.FooterKey.Render("/") + " search  " + m.styles.FooterKey.Render("space") + " toggle  "
	if supportsFilterMode(definition.Key) {
		footer += m.styles.FooterKey.Render("o") + " any/all  "
	}
	footer += m.styles.FooterKey.Render("enter") + " apply  " + m.styles.FooterKey.Render("x/c") + " clear  " + m.styles.FooterKey.Render("esc") + " cancel"
	lines = append(lines, "", truncateANSI(footer, width))
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
}

func (m Model) handleFilterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	panel := m.filterPanel
	if panel == nil {
		return m, nil
	}
	definitions := filtersForPage(m.page)
	if len(definitions) == 0 {
		m.filterPanel = nil
		return m, nil
	}
	if handleFilterPanelSearch(panel, msg) {
		options := cachedFilterPanelOptions(panel, func() []filterOption {
			definition := definitions[panel.Facet]
			return m.filterOptions(definition.Key, panel.Draft, panel.Modes)
		})
		panel.Option = min(panel.Option, max(0, len(options)-1))
		m.filterPanel = panel
		return m, nil
	}
	key := msg.String()
	switch key {
	case "esc":
		m.filterPanel = nil
		m.status = "Filters unchanged"
		return m, nil
	case "enter":
		m.filters = panel.Draft.Clone()
		m.filterModes = panel.Modes.Clone()
		m.filterPanel = nil
		m.cursor, m.boardColumn, m.boardCursor = 0, 0, 0
		m.rebuildRows()
		if summary := m.filterSummary(m.filters); summary != "" {
			m.status = "Filters: " + summary
		} else {
			m.status = "Filters cleared"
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
			return m.filterOptions(definitions[panel.Facet].Key, panel.Draft, panel.Modes)
		})
		if len(options) > 0 {
			panel.Option = min(panel.Option+1, len(options)-1)
		}
	case "k", "up":
		panel.Option = max(0, panel.Option-1)
	case " ", "space":
		definition := definitions[panel.Facet]
		options := cachedFilterPanelOptions(panel, func() []filterOption {
			return m.filterOptions(definition.Key, panel.Draft, panel.Modes)
		})
		if panel.Option >= 0 && panel.Option < len(options) {
			value := options[panel.Option].Value
			if value == emptyFilterValue && !panel.Draft.Has(definition.Key, value) {
				panel.Draft[definition.Key] = []string{value}
			} else {
				if value != emptyFilterValue {
					selected := panel.Draft[definition.Key]
					panel.Draft[definition.Key] = selected[:0]
					for _, current := range selected {
						if current != emptyFilterValue {
							panel.Draft[definition.Key] = append(panel.Draft[definition.Key], current)
						}
					}
				}
				panel.Draft.Toggle(definition.Key, value)
			}
			panel.invalidateOptions()
			options = cachedFilterPanelOptions(panel, func() []filterOption {
				return m.filterOptions(definition.Key, panel.Draft, panel.Modes)
			})
			panel.Option = min(panel.Option, max(0, len(options)-1))
		}
	case "o":
		key := definitions[panel.Facet].Key
		if supportsFilterMode(key) {
			if panel.Modes == nil {
				panel.Modes = FilterModes{}
			}
			if filterMode(panel.Modes, key) == FilterMatchAll {
				panel.Modes[key] = FilterMatchAny
			} else {
				panel.Modes[key] = FilterMatchAll
			}
			panel.invalidateOptions()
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
	m.filterPanel = panel
	return m, nil
}

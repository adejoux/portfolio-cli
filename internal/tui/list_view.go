package tui

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

func (m Model) renderList(width, height int) string {
	lines := []string{m.renderListHeading(width)}
	height--
	if m.page == PageSync {
		lines = append(lines, m.renderSyncSummary(width))
		height--
	}
	if summary := m.filterSummary(m.filters); summary != "" {
		lines = append(lines, m.styles.Muted.Render(truncate("Filters: "+summary+"  [F clear]", width)))
		height--
	}
	if m.searching {
		lines = append(lines, m.styles.Search.Render(truncate("Search: "+m.query+"_", width)))
		height--
	} else if m.query != "" {
		lines = append(lines, m.styles.Muted.Render(truncate("Filter: "+m.query+"  [esc clear]", width)))
		height--
	}
	if width >= 72 && height > 2 {
		lines = append(lines, m.renderListColumnHeader(width))
		height--
	}
	lines = append(lines, m.renderRows(width, max(1, height)))
	return strings.Join(lines, "\n")
}

func (m Model) renderRows(width, height int) string {
	if len(m.rows) == 0 {
		return m.styles.Muted.Render("No items")
	}
	width = max(1, width)
	height = max(1, height)
	visibleRows := max(1, (height+1)/2)
	start := 0
	if m.cursor >= visibleRows {
		start = m.cursor - visibleRows + 1
	}
	end := min(len(m.rows), start+visibleRows)
	lines := make([]string, 0, (end-start)*2)

	for i := start; i < end; i++ {
		lines = append(lines, m.renderRowBlock(m.rows[i], width, i == m.cursor)...)
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderListHeading(width int) string {
	title := map[Page]string{
		PagePortfolio:  "Portfolio",
		PageEpics:      "Epics",
		PageIssues:     "Issues",
		PageMilestones: "Milestones",
		PageProjects:   "Projects",
		PageSync:       "Sync changes",
	}[m.page]
	if title == "" {
		title = "Items"
	}
	count := fmt.Sprintf("%d item", len(m.rows))
	if len(m.rows) != 1 {
		count += "s"
	}
	left := m.styles.Heading.Render(title)
	right := m.styles.Muted.Render(count)
	if lipgloss.Width(left)+1+lipgloss.Width(right) > width {
		return m.styles.Heading.Render(truncate(title, width))
	}
	gap := max(1, width-lipgloss.Width(left)-lipgloss.Width(right))
	return truncateANSI(left+strings.Repeat(" ", gap)+right, width)
}

const listColumnGap = 3

type listColumnLayout struct {
	status       bool
	weight       bool
	updated      bool
	statusWidth  int
	weightWidth  int
	updatedWidth int
}

func listColumnsForWidth(width int) listColumnLayout {
	return listColumnLayout{
		status:       width >= 62,
		weight:       width >= 88,
		updated:      width >= 108,
		statusWidth:  14,
		weightWidth:  6,
		updatedWidth: 10,
	}
}

func (l listColumnLayout) render(status, weight, updated string) string {
	if !l.status {
		return ""
	}
	cells := []string{fitListColumn(status, l.statusWidth, false)}
	if l.weight {
		cells = append(cells, fitListColumn(weight, l.weightWidth, true))
	}
	if l.updated {
		cells = append(cells, fitListColumn(updated, l.updatedWidth, true))
	}
	return strings.Join(cells, strings.Repeat(" ", listColumnGap))
}

func fitListColumn(value string, width int, right bool) string {
	value = truncateANSI(value, width)
	padding := max(0, width-lipgloss.Width(value))
	if right {
		return strings.Repeat(" ", padding) + value
	}
	return value + strings.Repeat(" ", padding)
}

func (m Model) renderListColumnHeader(width int) string {
	layout := listColumnsForWidth(width)
	right := layout.render("STATUS", "WEIGHT", "UPDATED")
	gap := 0
	if right != "" {
		gap = 2
	}
	leftWidth := max(1, width-lipgloss.Width(right)-gap)
	line := padToWidth(truncate("  ITEM", leftWidth), leftWidth)
	if right != "" {
		line += strings.Repeat(" ", gap) + right
	}
	return m.styles.ListHeader.Inline(true).Render(padToWidth(line, width))
}

func (m Model) renderRowBlock(r row, width int, selected bool) []string {
	const gutterWidth = 2
	contentWidth := max(1, width-gutterWidth)
	indent := strings.Repeat("  ", r.Depth)
	branch := "  "
	if r.Expandable {
		if r.Expanded {
			branch = "▾ "
		} else {
			branch = "▸ "
		}
	} else if r.Depth > 0 {
		branch = "└─"
	}
	prefix := indent + branch + " " + m.syncSelectionMark(r) + m.kindSymbol(r) + " "
	right := m.rowPrimaryMetadata(r, width)
	rightWidth := lipgloss.Width(right)
	gap := 0
	if rightWidth > 0 {
		gap = 2
	}
	leftWidth := max(1, contentWidth-rightWidth-gap)
	title := r.Title
	if r.Kind == domain.KindIssue && strings.TrimSpace(r.RemoteRef) != "" {
		title = r.RemoteRef + " " + title
	}
	labels := ""
	if len(r.Labels) > 0 {
		available := leftWidth - lipgloss.Width(prefix) - 12
		if available > 3 {
			labels = m.compactLabels(r.Labels, min(available/2, 42))
		}
	}
	labelWidth := 0
	if labels != "" {
		labelWidth = lipgloss.Width(labels) + 2
	}
	titleWidth := max(1, leftWidth-lipgloss.Width(prefix)-labelWidth)
	titleStyle := m.stateTitleStyle(r.State)
	if selected {
		titleStyle = titleStyle.Bold(true)
	}
	left := prefix + titleStyle.Render(truncate(title, titleWidth))
	if labels != "" {
		left += "  " + labels
	}
	left = padToWidth(left, leftWidth)
	primary := left
	if rightWidth > 0 {
		primary += strings.Repeat(" ", gap) + right
	}
	primary = padToWidth(primary, contentWidth)

	secondaryPrefix := strings.Repeat(" ", min(contentWidth, lipgloss.Width(prefix)))
	secondaryWidth := max(1, contentWidth-lipgloss.Width(secondaryPrefix))
	secondaryText := m.rowSecondaryMetadata(r)
	if strings.TrimSpace(secondaryText) == "" {
		secondaryText = r.ID
	}
	secondary := secondaryPrefix + m.styles.Muted.Render(truncate(secondaryText, secondaryWidth))
	secondary = padToWidth(secondary, contentWidth)

	gutter := m.selectionGutter(selected)
	return []string{gutter + primary, gutter + secondary}
}

func (m Model) rowPrimaryMetadata(r row, width int) string {
	layout := listColumnsForWidth(width)
	if !layout.status {
		return ""
	}
	status := ""
	if r.Action != "" {
		if badge := m.syncPlanBadge(r); badge != "" {
			status = badge
		} else {
			status = syncBadge(m.styles, r.Action)
		}
	} else if summary := m.rowStatusSummary(r); summary != "" {
		status = m.styles.Status.Render(summary)
	}
	weight := m.styles.Muted.Render("—")
	if r.Weight != nil {
		weight = strconv.Itoa(*r.Weight)
	}
	updated := ""
	if !r.UpdatedAt.IsZero() {
		updated = m.styles.Muted.Render(r.UpdatedAt.Local().Format("2006-01-02"))
	}
	return layout.render(status, weight, updated)
}

func (m Model) rowStatusSummary(r row) string {
	if r.Kind == domain.KindIssue {
		status := strings.TrimSpace(r.Status)
		switch strings.ToLower(status) {
		case "", "open", "opened", "closed":
			return ""
		default:
			return status
		}
	}
	if r.OpenCount+r.ClosedCount > 0 {
		return fmt.Sprintf("%d/%d done", r.ClosedCount, r.OpenCount+r.ClosedCount)
	}
	if r.Kind == domain.KindEpic && r.ChildCount > 0 {
		return fmt.Sprintf("%d sub-epic", r.ChildCount)
	}
	return ""
}

func (m Model) rowSecondaryMetadata(r row) string {
	parts := []string{}
	add := func(value string) {
		if value = strings.TrimSpace(value); value != "" {
			parts = append(parts, value)
		}
	}
	if r.Action != "" {
		switch r.Action {
		case portfoliosync.ActionBlocked:
			add("why: " + r.BlockedReason)
		case portfoliosync.ActionPull:
			add("GitLab → local")
		case portfoliosync.ActionConflict:
			switch m.resolutions[r.ID] {
			case portfoliosync.ConflictLocal:
				add("local → GitLab")
			case portfoliosync.ConflictRemote:
				add("GitLab → local")
			default:
				add("choice required: local ↔ GitLab")
			}
		default:
			add("local → GitLab")
		}
		if state, ok := m.syncExecution[r.ID]; ok && (state.Status == syncExecutionFailed || state.Status == syncExecutionBlocked) && state.Error != "" {
			add("error: " + state.Error)
		}
		if len(r.Fields) > 0 {
			add("changed: " + strings.Join(r.Fields, ", "))
		}
	}
	if r.Kind == domain.KindIssue {
		if r.Weight != nil {
			add("weight " + strconv.Itoa(*r.Weight))
		}
	}
	if r.Project != "" && r.Kind != "project" {
		project := r.Project
		if item := m.findProject(r.Project); item != nil {
			project = item.Name
		}
		add("project " + project)
	}
	if r.Parent != "" {
		parent := r.Parent
		if item := m.findWorkItem(r.Parent); item != nil {
			parent = item.Title
		}
		add("epic " + parent)
	}
	if r.Milestone != "" {
		milestone := r.Milestone
		if item := m.findMilestone(r.Milestone); item != nil {
			milestone = item.Title
		}
		add("milestone " + milestone)
	}
	if r.Kind == domain.KindEpic && r.ChildCount > 0 {
		add(fmt.Sprintf("%d sub-epic(s)", r.ChildCount))
	}
	if r.OpenCount+r.ClosedCount > 0 {
		add(fmt.Sprintf("%d active / %d done", r.OpenCount, r.ClosedCount))
	}
	if r.StartDate != "" {
		add("start " + r.StartDate)
	}
	if r.DueDate != "" {
		add("due " + r.DueDate)
	}
	if r.RemoteRef != "" {
		add(r.RemoteRef)
	}
	if len(r.Owners) > 0 {
		add("owners " + m.compactAssignees(r.Owners))
	}
	if len(r.Assignees) > 0 {
		add("assignees " + m.compactAssignees(r.Assignees))
	}
	return strings.Join(parts, " · ")
}

func (m Model) compactAssignees(values []string) string {
	shown := values
	if len(shown) > 2 {
		shown = shown[:2]
	}
	labels := make([]string, 0, len(shown))
	for _, value := range shown {
		labels = append(labels, m.assigneeDisplayLabel(value))
	}
	result := strings.Join(labels, ", ")
	if len(values) > len(shown) {
		result += fmt.Sprintf(" +%d", len(values)-len(shown))
	}
	return result
}

func padToWidth(value string, width int) string {
	if lipgloss.Width(value) >= width {
		return value
	}
	return value + strings.Repeat(" ", width-lipgloss.Width(value))
}

func (m Model) selectionGutter(selected bool) string {
	if selected {
		return m.styles.SelectionMarker.Render("▌") + " "
	}
	return "  "
}

func (m Model) renderSelectedLine(value string, width int) string {
	width = max(2, width)
	contentWidth := width - 2
	return m.selectionGutter(true) + padToWidth(truncateANSI(value, contentWidth), contentWidth)
}

func (m Model) renderSelectedBlock(value string) string {
	lines := strings.Split(value, "\n")
	for i := range lines {
		lines[i] = m.selectionGutter(true) + lines[i]
	}
	return strings.Join(lines, "\n")
}

func (m Model) stateTitleStyle(state string) lipgloss.Style {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "closed":
		return m.styles.Closed
	case "open", "opened", "active":
		return m.styles.Open
	default:
		return m.styles.Title
	}
}

func (m Model) kindSymbol(r row) string {
	if r.Action != "" {
		switch r.Action {
		case portfoliosync.ActionBlocked:
			return m.styles.Conflict.Render("⚠")
		case portfoliosync.ActionConflict:
			return m.styles.Conflict.Render("!")
		case portfoliosync.ActionPull:
			return m.styles.Pull.Render("↓")
		case portfoliosync.ActionCreate, portfoliosync.ActionUpdate, portfoliosync.ActionClose:
			return m.styles.Push.Render("↑")
		}
	}
	switch r.Kind {
	case domain.KindEpic:
		return m.styles.Epic.Render("◈")
	case domain.KindIssue:
		return m.styles.Issue.Render("●")
	case domain.KindMilestone:
		return m.styles.Milestone.Render("◆")
	case "project":
		return m.styles.Project.Render("▣")
	default:
		return m.styles.Muted.Render("·")
	}
}

func (m Model) kindLabel(k domain.Kind) string {
	switch k {
	case domain.KindEpic:
		return m.styles.Epic.Render("◈ EPIC")
	case domain.KindIssue:
		return m.styles.Issue.Render("● ISSUE")
	case domain.KindMilestone:
		return m.styles.Milestone.Render("◆ MILESTONE")
	case "project":
		return m.styles.Project.Render("▣ PROJECT")
	default:
		return string(k)
	}
}

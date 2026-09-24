package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/domain"
)

func (m Model) importCounts(kind importFilterKind) (total, pending, imported int) {
	switch kind {
	case importFilterProjects:
		if m.projectImport == nil {
			return 0, 0, 0
		}
		for _, item := range m.projectImport.Items {
			total++
			if item.Imported {
				imported++
			} else {
				pending++
			}
		}
	case importFilterIssues, importFilterEpics:
		if m.workItemImport == nil {
			return 0, 0, 0
		}
		for _, item := range m.workItemImport.Items {
			total++
			if item.Imported {
				imported++
			} else {
				pending++
			}
		}
	case importFilterMilestones:
		if m.milestoneImport == nil {
			return 0, 0, 0
		}
		for _, item := range m.milestoneImport.Items {
			total++
			if item.Imported {
				imported++
			} else {
				pending++
			}
		}
	}
	return total, pending, imported
}

func importScope(filters FilterSet) string {
	values := filters[FilterImported]
	if len(values) != 1 {
		return "all"
	}
	switch values[0] {
	case "new", "imported":
		return values[0]
	default:
		return "all"
	}
}

func (m Model) renderImportScope(kind importFilterKind, filters FilterSet, width int) string {
	total, pending, imported := m.importCounts(kind)
	active := importScope(filters)
	tabs := []struct {
		key   string
		label string
		count int
	}{
		{key: "all", label: "All", count: total},
		{key: "new", label: "To import", count: pending},
		{key: "imported", label: "Imported", count: imported},
	}
	parts := make([]string, 0, len(tabs))
	for _, tab := range tabs {
		label := fmt.Sprintf("%s %d", tab.label, tab.count)
		if tab.key == active {
			parts = append(parts, m.styles.ActiveTab.Render(label))
		} else {
			parts = append(parts, m.styles.Tab.Render(label))
		}
	}
	return truncateANSI(strings.Join(parts, " "), width)
}

func (m Model) renderImportHeader(title, subtitle string, kind importFilterKind, selected int, searching bool, query string, filters FilterSet, width int) []string {
	titleLine := m.styles.Title.Render(title)
	if selected >= 0 {
		titleLine += "  " + m.styles.Chip.Render(fmt.Sprintf("%d selected", selected))
	}
	lines := []string{
		truncateANSI(titleLine, width),
		m.styles.Muted.Render(truncate(subtitle, width)),
		m.renderImportScope(kind, filters, width),
	}
	search := "Search: /"
	if query != "" {
		search = "Search: " + query
	}
	if searching {
		search = "Search: " + query + "_"
		lines = append(lines, m.styles.Search.Render(truncate(search, width)))
	} else {
		lines = append(lines, m.styles.Muted.Render(truncate(search, width)))
	}
	if summary := importFilterSummary(kind, filters); summary != "" {
		lines = append(lines, m.styles.Muted.Render("Filters: "+truncate(summary, max(10, width-9))+"  [f edit · F clear]"))
	}
	lines = append(lines, "")
	return lines
}

func (m Model) importStateBadge(imported bool) string {
	if imported {
		return m.styles.Closed.Render("IMPORTED")
	}
	return m.styles.Open.Render("NEW")
}

func importStateText(imported bool) string {
	if imported {
		return "imported"
	}
	return "new"
}

func importSelectionMark(selected bool) string {
	if selected {
		return "●"
	}
	return "○"
}

func importSecondaryLine(parts ...string) string {
	visible := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			visible = append(visible, strings.TrimSpace(part))
		}
	}
	return strings.Join(visible, " · ")
}

func importDate(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Local().Format("2006-01-02")
}

func (m Model) renderImportSummary(total, matching, selected int, extra string, width int) string {
	parts := []string{fmt.Sprintf("Loaded: %d", total), fmt.Sprintf("Matching: %d", matching)}
	if selected >= 0 {
		parts = append(parts, fmt.Sprintf("Selected: %d", selected))
	}
	if strings.TrimSpace(extra) != "" {
		parts = append(parts, extra)
	}
	return m.styles.Muted.Render(truncate(strings.Join(parts, " · "), width))
}

func (m Model) renderImportHelp(kind importFilterKind, filterOpen bool, width, height int) string {
	lines := []string{
		m.styles.Title.Render("Import actions"),
		m.styles.Muted.Render("Shortcuts available in the current panel."),
		"",
	}
	if filterOpen {
		lines = append(lines,
			m.styles.Heading.Render("Filter facets"),
			"  h/l or ←/→   change facet",
			"  j/k or ↑/↓   move through values",
			"  space        toggle value",
			"  enter        apply filters",
			"  x            clear current facet",
			"  c            clear every facet",
			"  esc          cancel filters",
		)
	} else {
		lines = append(lines,
			m.styles.Heading.Render("Navigation"),
			"  j/k or ↑/↓   move through entries",
			"  d            show entry details",
			"",
			m.styles.Heading.Render("Search and filters"),
			"  /            search",
			"  f            edit facets",
			"  n            toggle only items to import",
			"  F            clear filters",
			"",
			m.styles.Heading.Render("Import"),
		)
		if kind == importFilterIssues || kind == importFilterEpics {
			lines = append(lines,
				"  space        select entry",
				"  a            select all visible entries",
				"  enter        import selection or current entry",
				"  m            load the next page when available",
			)
			if kind == importFilterEpics {
				lines = append(lines, "  c            toggle recursive children")
			}
		} else {
			lines = append(lines, "  enter        import or refresh current entry")
		}
		lines = append(lines, "  esc          close import browser")
	}
	lines = append(lines, "", m.styles.Muted.Render("? or Esc closes this help"))
	boxWidth := min(max(34, width-4), 78)
	box := m.styles.DiffBox.Width(boxWidth).Render(strings.Join(lines, "\n"))
	return cropLinesFrom(box, 0, height)
}

func (m Model) renderProjectImportDetails(width, height int) string {
	im := m.projectImport
	if im == nil || len(im.Visible) == 0 {
		return m.styles.Muted.Render("No project selected")
	}
	entry := im.Items[im.Visible[im.Cursor]]
	lines := []string{
		m.styles.Title.Render("Project import details"),
		"",
		detailFieldLine("Name      ", entry.Remote.Name, width, m.styles.Project),
		detailFieldLine("Path      ", entry.Remote.PathWithNamespace, width, m.styles.Muted),
		detailFieldLine("Import    ", importStateText(entry.Imported), width, m.styles.Muted),
	}
	if entry.LocalID != "" {
		lines = append(lines, detailFieldLine("Local ID  ", entry.LocalID, width, m.styles.Muted))
	}
	if entry.Remote.WebURL != "" {
		lines = append(lines, detailFieldLine("GitLab URL", entry.Remote.WebURL, width, m.styles.Muted))
	}
	if entry.Remote.Description != "" {
		lines = append(lines, "", m.styles.Heading.Render("Description"), wrapPlain(entry.Remote.Description, max(10, width-2)))
	}
	lines = append(lines, "", m.styles.Muted.Render("d or Esc closes details"))
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
}

func (m Model) renderWorkItemImportDetails(width, height int) string {
	im := m.workItemImport
	if im == nil || len(im.Visible) == 0 {
		return m.styles.Muted.Render("No work item selected")
	}
	entry := im.Items[im.Visible[im.Cursor]]
	ref := "#" + entry.IID
	if entry.Kind == domain.KindEpic {
		ref = "&" + entry.IID
	}
	lines := []string{
		m.styles.Title.Render("Work item import details"),
		"",
		detailFieldLine("Reference ", ref, width, m.styles.Muted),
		detailFieldLine("Title     ", entry.Title, width, m.styles.Title),
		detailFieldLine("State     ", entry.State, width, m.stateTitleStyle(entry.State)),
		detailFieldLine("Import    ", importStateText(entry.Imported), width, m.styles.Muted),
	}
	if entry.ProjectPath != "" {
		lines = append(lines, detailFieldLine("Project   ", entry.ProjectPath, width, m.styles.Project))
	} else if entry.Project != "" {
		lines = append(lines, detailFieldLine("Project   ", entry.Project, width, m.styles.Project))
	}
	if entry.LocalID != "" {
		lines = append(lines, detailFieldLine("Local ID  ", entry.LocalID, width, m.styles.Muted))
	}
	if entry.WebURL != "" {
		lines = append(lines, detailFieldLine("GitLab URL", entry.WebURL, width, m.styles.Muted))
	}
	if created := importDate(entry.CreatedAt); created != "" {
		lines = append(lines, detailFieldLine("Created   ", created, width, m.styles.Muted))
	}
	if updated := importDate(entry.UpdatedAt); updated != "" {
		lines = append(lines, detailFieldLine("Updated   ", updated, width, m.styles.Muted))
	}
	lines = append(lines, "", m.styles.Muted.Render("d or Esc closes details"))
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
}

func (m Model) renderMilestoneImportDetails(width, height int) string {
	im := m.milestoneImport
	if im == nil || len(im.Visible) == 0 {
		return m.styles.Muted.Render("No milestone selected")
	}
	entry := im.Items[im.Visible[im.Cursor]]
	lines := []string{
		m.styles.Title.Render("Milestone import details"),
		"",
		detailFieldLine("Reference ", fmt.Sprintf("%%%d", entry.Remote.IID), width, m.styles.Muted),
		detailFieldLine("Title     ", entry.Remote.Title, width, m.styles.Milestone),
		detailFieldLine("State     ", entry.Remote.State, width, m.stateTitleStyle(entry.Remote.State)),
		detailFieldLine("Import    ", importStateText(entry.Imported), width, m.styles.Muted),
	}
	if entry.LocalID != "" {
		lines = append(lines, detailFieldLine("Local ID  ", entry.LocalID, width, m.styles.Muted))
	}
	if entry.Remote.StartDate != "" {
		lines = append(lines, detailFieldLine("Start     ", entry.Remote.StartDate, width, m.styles.Muted))
	}
	if entry.Remote.DueDate != "" {
		lines = append(lines, detailFieldLine("Due       ", entry.Remote.DueDate, width, m.styles.Muted))
	}
	if entry.Remote.WebURL != "" {
		lines = append(lines, detailFieldLine("GitLab URL", entry.Remote.WebURL, width, m.styles.Muted))
	}
	if entry.Remote.Description != "" {
		lines = append(lines, "", m.styles.Heading.Render("Description"), wrapPlain(entry.Remote.Description, max(10, width-2)))
	}
	lines = append(lines, "", m.styles.Muted.Render("d or Esc closes details"))
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
}

package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/tuikit/textutil"
)

func (m Model) importCounts(kind importFilterKind) (int, map[importItemState]int) {
	counts := map[importItemState]int{}
	total := 0
	count := func(state importItemState) {
		if state == "" {
			state = importItemNew
		}
		total++
		counts[state]++
	}
	switch kind {
	case importFilterProjects:
		if m.projectImport == nil {
			return total, counts
		}
		for _, item := range m.projectImport.Items {
			count(effectiveImportState(item.ImportState, item.Imported))
		}
	case importFilterIssues, importFilterEpics:
		if m.workItemImport == nil {
			return total, counts
		}
		for _, item := range m.workItemImport.Items {
			count(effectiveImportState(item.ImportState, item.Imported))
		}
	case importFilterMilestones:
		if m.milestoneImport == nil {
			return total, counts
		}
		for _, item := range m.milestoneImport.Items {
			count(effectiveImportState(item.ImportState, item.Imported))
		}
	}
	return total, counts
}

func importScope(filters FilterSet) string {
	values := filters[FilterImported]
	if len(values) == 2 && containsString(values, string(importItemNew)) && containsString(values, string(importItemUpdateAvailable)) {
		return "actionable"
	}
	if len(values) != 1 {
		return "all"
	}
	return values[0]
}

func (m Model) renderImportScope(kind importFilterKind, filters FilterSet, width int) string {
	total, counts := m.importCounts(kind)
	active := importScope(filters)
	tabs := []struct {
		key   string
		label string
		count int
	}{
		{key: "all", label: "All", count: total},
		{key: "actionable", label: "Actionable", count: counts[importItemNew] + counts[importItemUpdateAvailable]},
		{key: string(importItemNew), label: "New", count: counts[importItemNew]},
		{key: string(importItemUpdateAvailable), label: "Updates", count: counts[importItemUpdateAvailable]},
		{key: string(importItemUpToDate), label: "Up to date", count: counts[importItemUpToDate]},
		{key: string(importItemBlocked), label: "Blocked", count: counts[importItemBlocked]},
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
	return textutil.TruncateANSI(strings.Join(parts, " "), width)
}

func (m Model) renderImportHeader(title, subtitle string, kind importFilterKind, selected int, searching bool, query string, filters FilterSet, width int) []string {
	titleLine := m.styles.Title.Render(title)
	if selected >= 0 {
		titleLine += "  " + m.styles.Chip.Render(fmt.Sprintf("%d selected", selected))
	}
	lines := []string{
		textutil.TruncateANSI(titleLine, width),
		m.styles.Muted.Render(textutil.Truncate(subtitle, width)),
		m.renderImportScope(kind, filters, width),
	}
	search := "Search: /"
	if query != "" {
		search = "Search: " + query
	}
	if searching {
		search = "Search: " + query + "_"
		lines = append(lines, m.styles.Search.Render(textutil.Truncate(search, width)))
	} else {
		lines = append(lines, m.styles.Muted.Render(textutil.Truncate(search, width)))
	}
	if summary := importFilterSummary(kind, filters); summary != "" {
		lines = append(lines, m.styles.Muted.Render("Filters: "+textutil.Truncate(summary, max(10, width-9))+"  [f edit · F clear]"))
	}
	lines = append(lines, "")
	return lines
}

func (m Model) importStateBadge(state importItemState) string {
	switch state {
	case importItemUpdateAvailable:
		return m.styles.ActiveTab.Render("UPDATE")
	case importItemUpToDate:
		return m.styles.Closed.Render("UP TO DATE")
	case importItemBlocked:
		return m.styles.Conflict.Render("BLOCKED")
	default:
		return m.styles.Open.Render("NEW")
	}
}

func importStateText(state importItemState) string {
	return importItemStateLabel(state)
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

func (m Model) appendImportDiffs(lines []string, diffs []importFieldDiff, blockedReason string, width int) []string {
	if strings.TrimSpace(blockedReason) != "" {
		lines = append(lines, "", m.styles.Heading.Render("Blocked"), textutil.Wrap(blockedReason, max(10, width-2)))
	}
	if len(diffs) == 0 {
		return lines
	}
	lines = append(lines, "", m.styles.Heading.Render("Changes from local"))
	for _, diff := range diffs {
		local := diff.Local
		remote := diff.Remote
		if strings.TrimSpace(local) == "" {
			local = "(empty)"
		}
		if strings.TrimSpace(remote) == "" {
			remote = "(empty)"
		}
		lines = append(lines,
			m.styles.Chip.Render(diff.Field),
			m.styles.Muted.Render("  local  "+textutil.Truncate(local, max(8, width-11))),
			"  GitLab "+textutil.Truncate(remote, max(8, width-11)),
		)
	}
	return lines
}

func (m Model) renderImportSummary(total, matching, selected int, extra string, width int) string {
	parts := []string{fmt.Sprintf("Loaded: %d", total), fmt.Sprintf("Matching: %d", matching)}
	if selected >= 0 {
		parts = append(parts, fmt.Sprintf("Selected: %d", selected))
	}
	if strings.TrimSpace(extra) != "" {
		parts = append(parts, extra)
	}
	return m.styles.Muted.Render(textutil.Truncate(strings.Join(parts, " · "), width))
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
			"  /            search values",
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
			"  n            toggle actionable items",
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
				"  g            cycle grouping",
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
	return textutil.CropLines(box, 0, height)
}

func (r *importBatchReport) failedEntries() []workItemImportEntry {
	if r == nil {
		return nil
	}
	entries := make([]workItemImportEntry, 0)
	for _, result := range r.Items {
		if result.Err != nil {
			entries = append(entries, result.Entry)
		}
	}
	return entries
}

func (m Model) renderImportBatchReport(width, height int) string {
	report := m.importReport
	if report == nil {
		return ""
	}
	succeeded, failed, refreshed := 0, 0, 0
	for _, result := range report.Items {
		if result.Err != nil {
			failed++
			continue
		}
		succeeded++
		if result.Refreshed {
			refreshed++
		}
	}
	lines := []string{
		m.styles.Title.Render("Import report"),
		m.styles.Muted.Render(fmt.Sprintf("%d succeeded · %d refreshed · %d failed", succeeded, refreshed, failed)),
		"",
	}
	available := max(1, height-len(lines)-3)
	for index, result := range report.Items {
		if index >= available {
			lines = append(lines, m.styles.Muted.Render(fmt.Sprintf("… %d more result(s)", len(report.Items)-index)))
			break
		}
		ref := importWorkItemReference(result.Entry) + result.Entry.IID
		if result.Err != nil {
			line := m.styles.Conflict.Render("✗") + " " + ref + "  " + result.Entry.Title
			lines = append(lines, textutil.TruncateANSI(line, width), m.styles.Muted.Render("  "+textutil.Truncate(result.Err.Error(), max(8, width-2))))
			continue
		}
		verb := "imported"
		if result.Refreshed {
			verb = "refreshed"
		}
		line := m.styles.Open.Render("✓") + " " + ref + "  " + result.Entry.Title
		meta := verb
		if result.LocalID != "" {
			meta += " · local " + result.LocalID
		}
		lines = append(lines, textutil.TruncateANSI(line, width), m.styles.Muted.Render("  "+textutil.Truncate(meta, max(8, width-2))))
	}
	footerPairs := []string{"enter/esc", "close"}
	if failed > 0 {
		footerPairs = append([]string{"r", "retry failed"}, footerPairs...)
	}
	lines = append(lines, "", m.hints(width, footerPairs...))
	return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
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
		detailFieldLine("Import    ", importStateText(effectiveImportState(entry.ImportState, entry.Imported)), width, m.styles.Muted),
	}
	if entry.LocalID != "" {
		lines = append(lines, detailFieldLine("Local ID  ", entry.LocalID, width, m.styles.Muted))
	}
	if entry.Remote.WebURL != "" {
		lines = append(lines, detailFieldLine("GitLab URL", entry.Remote.WebURL, width, m.styles.Muted))
	}
	if entry.Remote.Description != "" {
		lines = append(lines, "", m.styles.Heading.Render("Description"), textutil.Wrap(entry.Remote.Description, max(10, width-2)))
	}
	lines = m.appendImportDiffs(lines, entry.Diffs, entry.BlockedReason, width)
	lines = append(lines, "", m.styles.Muted.Render("d or Esc closes details"))
	return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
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
		detailFieldLine("Import    ", importStateText(effectiveImportState(entry.ImportState, entry.Imported)), width, m.styles.Muted),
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
	if len(entry.Labels) > 0 {
		lines = append(lines, detailFieldLine("Labels    ", strings.Join(entry.Labels, ", "), width, m.styles.Muted))
	}
	lines = m.appendImportDiffs(lines, entry.Diffs, entry.BlockedReason, width)
	lines = append(lines, "", m.styles.Muted.Render("d or Esc closes details"))
	return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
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
		detailFieldLine("Import    ", importStateText(effectiveImportState(entry.ImportState, entry.Imported)), width, m.styles.Muted),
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
		lines = append(lines, "", m.styles.Heading.Render("Description"), textutil.Wrap(entry.Remote.Description, max(10, width-2)))
	}
	lines = m.appendImportDiffs(lines, entry.Diffs, entry.BlockedReason, width)
	lines = append(lines, "", m.styles.Muted.Render("d or Esc closes details"))
	return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
}

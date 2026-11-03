package tui

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/tuikit/textutil"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	portfolioimport "github.com/adejoux/portfolio-cli/internal/importer"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

type workItemImportEntry struct {
	Kind          domain.Kind
	IID           string
	Title         string
	State         string
	ProjectID     string
	Project       string
	ProjectPath   string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	WebURL        string
	Labels        []string
	Imported      bool
	LocalID       string
	ImportState   importItemState
	Diffs         []importFieldDiff
	BlockedReason string
}

type workItemImportModel struct {
	Kind         domain.Kind
	Items        []workItemImportEntry
	Visible      []int
	Cursor       int
	Query        string
	Searching    bool
	WithChildren bool
	Selected     map[string]bool
	Facets       importFilterState
	GroupBy      importGroupMode

	HasNextPage       bool
	EndCursor         string
	LoadingMore       bool
	AutoLoadRemaining int
	SkippedUnmapped   int
}

type importBatchItemResult struct {
	Entry     workItemImportEntry
	LocalID   string
	Refreshed bool
	Err       error
}

type importBatchReport struct {
	Kind         domain.Kind
	Items        []importBatchItemResult
	WithChildren bool
}

// refreshImportBrowsers reconciles the loaded GitLab pages with the local files
// after an import. Keep the query, facets and cursor while updating ✓ markers.
func (m *Model) refreshImportBrowsers() {
	snapshot := portfoliosync.Snapshot{Items: map[string]portfoliosync.SnapshotItem{}}
	if m.store != nil {
		if loaded, err := m.store.Load(m.remote); err == nil {
			snapshot = loaded
		}
	}
	if m.projectImport != nil {
		linked := map[string]*domain.Project{}
		for _, project := range m.projects {
			if project == nil || project.GitLab.Path == "" ||
				(project.GitLab.Remote != "" && project.GitLab.Remote != m.remote) {
				continue
			}
			linked[strings.ToLower(strings.Trim(project.GitLab.Path, "/"))] = project
		}
		for i := range m.projectImport.Items {
			entry := &m.projectImport.Items[i]
			local := linked[strings.ToLower(strings.Trim(entry.Remote.PathWithNamespace, "/"))]
			entry.Imported, entry.LocalID = local != nil, ""
			if local != nil {
				entry.LocalID = local.ID
			}
			entry.ImportState, entry.Diffs = projectTUIImportState(local, entry.Remote.Name, entry.Remote.Description)
		}
		m.projectImport.rebuild()
	}
	if m.workItemImport != nil {
		for i := range m.workItemImport.Items {
			entry := &m.workItemImport.Items[i]
			entry.Imported, entry.LocalID, entry.Diffs = false, "", nil
			entry.BlockedReason = ""
			if m.portfolioIndex == nil {
				entry.ImportState = importItemBlocked
				entry.BlockedReason = "Load the portfolio before importing this item."
				continue
			}
			projectID := ""
			if entry.Kind == domain.KindIssue {
				if project := m.portfolioIndex.ProjectByGitLabPath(entry.ProjectPath); project != nil {
					projectID, entry.ProjectID, entry.Project = project.ID, project.ID, project.Name
				} else {
					entry.ImportState = importItemBlocked
					entry.BlockedReason = "Import project " + entry.ProjectPath + " first."
					continue
				}
			}
			if local := m.portfolioIndex.ItemByRemoteIID(projectID, entry.IID, entry.Kind); local != nil {
				entry.Imported, entry.LocalID = true, local.ID
				entry.ImportState, entry.Diffs = workItemTUIImportState(local, snapshot.Items[local.ID], entry.Title, entry.State, entry.UpdatedAt)
			} else {
				entry.ImportState = importItemNew
			}
		}
		m.workItemImport.rebuild()
	}
	if m.milestoneImport != nil {
		linked := map[string]*domain.Milestone{}
		for _, milestone := range m.milestones {
			if milestone == nil {
				continue
			}
			if ref, ok := milestone.Remotes[m.remote]; ok {
				if ref.ID != "" {
					linked[ref.ID] = milestone
				}
				if ref.IID != "" {
					linked["iid:"+ref.IID] = milestone
				}
			}
		}
		for i := range m.milestoneImport.Items {
			entry := &m.milestoneImport.Items[i]
			local := linked[strconv.Itoa(entry.Remote.ID)]
			if local == nil {
				local = linked["iid:"+strconv.Itoa(entry.Remote.IID)]
			}
			entry.Imported, entry.LocalID = local != nil, ""
			if local != nil {
				entry.LocalID = local.ID
			}
			entry.ImportState, entry.Diffs = milestoneTUIImportState(local, entry.Remote.Title, entry.Remote.State, entry.Remote.Description, entry.Remote.StartDate, entry.Remote.DueDate)
		}
		m.milestoneImport.rebuild()
	}
}

func (m *workItemImportModel) rebuild() {
	m.Visible = m.Visible[:0]
	now := time.Now()
	scores := map[int]int{}
	for idx, item := range m.Items {
		score, queryMatch := workItemImportSearchScore(item, m.Query)
		if queryMatch && importItemMatchesFilters(m.Facets.Filters, "", func(key FilterKey) []string {
			return workItemImportFilterValues(item, key, now)
		}) {
			m.Visible = append(m.Visible, idx)
			scores[idx] = score
		}
	}
	if strings.TrimSpace(m.Query) != "" {
		sort.SliceStable(m.Visible, func(i, j int) bool {
			if scores[m.Visible[i]] != scores[m.Visible[j]] {
				return scores[m.Visible[i]] > scores[m.Visible[j]]
			}
			a, b := m.Items[m.Visible[i]], m.Items[m.Visible[j]]
			updatedA, updatedB := workItemImportUpdatedAt(a), workItemImportUpdatedAt(b)
			if !updatedA.Equal(updatedB) {
				if updatedA.IsZero() {
					return false
				}
				if updatedB.IsZero() {
					return true
				}
				return updatedA.After(updatedB)
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		})
	} else {
		sort.SliceStable(m.Visible, func(i, j int) bool {
			a, b := m.Items[m.Visible[i]], m.Items[m.Visible[j]]
			updatedA, updatedB := workItemImportUpdatedAt(a), workItemImportUpdatedAt(b)
			if !updatedA.Equal(updatedB) {
				if updatedA.IsZero() {
					return false
				}
				if updatedB.IsZero() {
					return true
				}
				return updatedA.After(updatedB)
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		})
	}
	if m.GroupBy != "" && m.GroupBy != importGroupNone {
		sort.SliceStable(m.Visible, func(i, j int) bool {
			a := workItemImportGroup(m.Items[m.Visible[i]], m.GroupBy)
			b := workItemImportGroup(m.Items[m.Visible[j]], m.GroupBy)
			return strings.ToLower(a) < strings.ToLower(b)
		})
	}
	if m.Cursor >= len(m.Visible) {
		m.Cursor = max(0, len(m.Visible)-1)
	}
}

func (m *workItemImportModel) loadedStatus(kind domain.Kind) string {
	status := fmt.Sprintf("Loaded %d GitLab %ss", len(m.Items), kind)
	if m.SkippedUnmapped > 0 {
		status += fmt.Sprintf(" · %d skipped (unmapped projects)", m.SkippedUnmapped)
	}
	return status
}

func workItemImportKey(entry workItemImportEntry) string {
	if entry.Kind == domain.KindIssue {
		project := entry.ProjectID
		if project == "" {
			project = entry.ProjectPath
		}
		return project + ":" + entry.IID
	}
	return entry.IID
}

func importKindPlural(kind domain.Kind) string {
	if kind == domain.KindEpic {
		return "epic(s)"
	}
	return "issue(s)"
}

func importKindLabel(kind domain.Kind) string {
	if kind == domain.KindEpic {
		return "Epic"
	}
	return "Issue"
}

func importWorkItemReference(entry workItemImportEntry) string {
	if entry.ProjectPath != "" {
		return entry.ProjectPath + "#"
	}
	if entry.Kind == domain.KindEpic {
		return "&"
	}
	return "#"
}

func (m *workItemImportModel) ensureSelection() {
	if m.Selected == nil {
		m.Selected = make(map[string]bool)
	}
}

func (m *workItemImportModel) selectedEntries() []workItemImportEntry {
	if m == nil || (m.Kind != domain.KindIssue && m.Kind != domain.KindEpic) || len(m.Selected) == 0 {
		return nil
	}
	out := make([]workItemImportEntry, 0, len(m.Selected))
	for _, entry := range m.Items {
		if entry.ImportState != importItemBlocked && m.Selected[workItemImportKey(entry)] {
			out = append(out, entry)
		}
	}
	return out
}

func (m *workItemImportModel) selectedCount() int {
	return len(m.selectedEntries())
}

func (m *workItemImportModel) selectedVisibleCount() int {
	if m == nil || (m.Kind != domain.KindIssue && m.Kind != domain.KindEpic) || len(m.Selected) == 0 {
		return 0
	}
	count := 0
	for _, index := range m.Visible {
		if m.Selected[workItemImportKey(m.Items[index])] {
			count++
		}
	}
	return count
}

func (m *workItemImportModel) toggleCurrentSelection() {
	if m == nil || (m.Kind != domain.KindIssue && m.Kind != domain.KindEpic) || len(m.Visible) == 0 {
		return
	}
	m.ensureSelection()
	entry := m.Items[m.Visible[m.Cursor]]
	if entry.ImportState == importItemBlocked {
		return
	}
	key := workItemImportKey(entry)
	if m.Selected[key] {
		delete(m.Selected, key)
	} else {
		m.Selected[key] = true
	}
}

func (m *workItemImportModel) toggleVisibleSelection() {
	if m == nil || (m.Kind != domain.KindIssue && m.Kind != domain.KindEpic) || len(m.Visible) == 0 {
		return
	}
	m.ensureSelection()
	allSelected := true
	for _, idx := range m.Visible {
		if m.Items[idx].ImportState == importItemBlocked {
			continue
		}
		if !m.Selected[workItemImportKey(m.Items[idx])] {
			allSelected = false
			break
		}
	}
	for _, idx := range m.Visible {
		if m.Items[idx].ImportState == importItemBlocked {
			continue
		}
		key := workItemImportKey(m.Items[idx])
		if allSelected {
			delete(m.Selected, key)
		} else {
			m.Selected[key] = true
		}
	}
}

func (m Model) handleWorkItemImportKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	im := m.workItemImport
	if im == nil {
		return m, nil
	}
	key := msg.String()
	if m.importReport != nil {
		switch key {
		case "esc", "enter":
			m.importReport = nil
			m.err = nil
			m.status = "Import report closed"
		case "r":
			failed := m.importReport.failedEntries()
			if len(failed) == 0 {
				m.status = "No failed import to retry"
				return m, nil
			}
			withChildren := m.importReport.WithChildren
			m.importReport = nil
			m.busy = true
			m.err = nil
			m.status = fmt.Sprintf("Retrying %d failed %s…", len(failed), importKindPlural(im.Kind))
			return m, m.importRecentWorkItemsCmd(failed, withChildren)
		}
		return m, nil
	}
	if m.importHelp {
		if key == "?" || key == "esc" {
			m.importHelp = false
		}
		return m, nil
	}
	if key == "?" {
		m.importHelp = true
		return m, nil
	}
	if m.importDetails {
		if key == "d" || key == "esc" {
			m.importDetails = false
		}
		return m, nil
	}
	if im.Facets.Panel != nil {
		return m.handleImportFilterKey(msg)
	}

	if im.Searching {
		switch key {
		case "esc":
			im.Searching = false
		case "enter":
			im.Searching = false
		case "backspace":
			if len(im.Query) > 0 {
				_, size := utf8.DecodeLastRuneInString(im.Query)
				im.Query = im.Query[:len(im.Query)-size]
				im.rebuild()
			}
		default:
			if text := msg.Key().Text; text != "" {
				im.Query += text
				im.rebuild()
			}
		}
		return m, nil
	}

	switch key {
	case "esc":
		m.workItemImport = nil
		m.importHelp, m.importDetails = false, false
		m.status = "GitLab import cancelled"

	case "d":
		if len(im.Visible) > 0 {
			m.importDetails = true
		}

	case "j", "down":
		if im.Cursor < len(im.Visible)-1 {
			im.Cursor++
		}
		if im.HasNextPage && !im.LoadingMore && len(im.Visible) > 0 && im.Cursor >= len(im.Visible)-5 {
			im.LoadingMore = true
			m.status = "Loading more GitLab work items…"
			return m, m.listRecentWorkItemsPageCmd(im.Kind, im.EndCursor, true)
		}

	case "k", "up":
		if im.Cursor > 0 {
			im.Cursor--
		}

	case "/":
		im.Searching = true

	case "f":
		im.Facets.Panel = &filterPanel{Draft: im.Facets.Filters.Clone()}
		m.status = "Edit import filters"
	case "g":
		im.cycleGroup()
		im.rebuild()
		im.Cursor = 0
		m.status = "Grouping: " + string(im.GroupBy)
	case "n":
		kind := importFilterIssues
		if im.Kind == domain.KindEpic {
			kind = importFilterEpics
		}
		return m, m.toggleUnimportedImport(kind)

	case "F", "shift+f":
		im.Facets.Filters = FilterSet{}
		im.Cursor = 0
		im.rebuild()
		kind := importFilterIssues
		if im.Kind == domain.KindEpic {
			kind = importFilterEpics
		}
		m.rememberImportFilters(kind, im.Facets.Filters)
		m.status = "Import filters cleared"

	case "m":
		if im.HasNextPage && !im.LoadingMore {
			im.LoadingMore = true
			im.AutoLoadRemaining = 0
			m.status = "Loading more GitLab work items…"
			return m, m.listRecentWorkItemsPageCmd(im.Kind, im.EndCursor, true)
		}

	case " ", "space":
		if im.Kind == domain.KindIssue || im.Kind == domain.KindEpic {
			im.toggleCurrentSelection()
			m.status = fmt.Sprintf("%d %s selected", im.selectedCount(), importKindPlural(im.Kind))
		}

	case "a":
		if im.Kind == domain.KindIssue || im.Kind == domain.KindEpic {
			im.toggleVisibleSelection()
			m.status = fmt.Sprintf("%d %s selected", im.selectedCount(), importKindPlural(im.Kind))
		}

	case "c":
		if im.Kind == domain.KindEpic {
			im.WithChildren = !im.WithChildren
			if im.WithChildren {
				m.status = "Epic import will include descendants"
			} else {
				m.status = "Epic import will import only the selected epic"
			}
		}

	case "enter":
		if len(im.Visible) == 0 {
			m.status = "No GitLab work item selected"
			return m, nil
		}

		if im.Kind == domain.KindIssue || im.Kind == domain.KindEpic {
			selected := im.selectedEntries()
			if len(selected) > 0 {
				m.busy = true
				m.status = fmt.Sprintf("Importing %d selected GitLab %s…", len(selected), importKindPlural(im.Kind))
				return m, m.importRecentWorkItemsCmd(selected, im.WithChildren)
			}
		}

		entry := im.Items[im.Visible[im.Cursor]]
		if entry.ImportState == importItemBlocked {
			m.err = fmt.Errorf("%s", entry.BlockedReason)
			m.status = "This item is blocked"
			return m, nil
		}
		m.busy = true
		if entry.Imported {
			m.status = fmt.Sprintf("Refreshing %s %s from GitLab…", entry.Kind, entry.Title)
		} else {
			m.status = fmt.Sprintf("Importing %s %s from GitLab…", entry.Kind, entry.Title)
		}
		return m, m.importRecentWorkItemCmd(entry, im.WithChildren)
	}
	return m, nil
}

func (m Model) renderWorkItemImport(width, height int) string {
	im := m.workItemImport
	if im == nil {
		return ""
	}
	if m.importReport != nil {
		return m.renderImportBatchReport(width, height)
	}
	filterKind := importFilterIssues
	if im.Kind == domain.KindEpic {
		filterKind = importFilterEpics
	}
	if m.importHelp {
		return m.renderImportHelp(filterKind, im.Facets.Panel != nil, width, height)
	}
	if im.Facets.Panel != nil {
		return m.renderImportFilterPanel(filterKind, width, height)
	}
	if m.importDetails {
		return m.renderWorkItemImportDetails(width, height)
	}
	title := "Import recent GitLab issues"
	if im.Kind == domain.KindEpic {
		title = "Import recent GitLab epics"
	}
	lines := m.renderImportHeader(
		title, "Newest first · imported items remain available for refresh.",
		filterKind, im.selectedCount(), im.Searching, im.Query, im.Facets.Filters, width,
	)
	if im.Kind == domain.KindEpic {
		children := "on"
		if !im.WithChildren {
			children = "off"
		}
		lines = append(lines, m.styles.Muted.Render("Recursive children: "+children+"  [c toggle]"))
	}
	grouping := im.GroupBy
	if grouping == "" {
		grouping = importGroupNone
	}
	lines = append(lines, m.styles.Muted.Render("Grouping: "+string(grouping)+"  [g cycle]"))

	listHeight := max(1, (height-len(lines)-3)/2)
	if len(im.Visible) == 0 {
		message := "No matching GitLab work items"
		if im.SkippedUnmapped > 0 {
			message += fmt.Sprintf(" (%d skipped because their project is not mapped locally)", im.SkippedUnmapped)
		}
		lines = append(lines, "", m.styles.Muted.Render(message))
	} else {
		start := 0
		if im.Cursor >= listHeight {
			start = im.Cursor - listHeight + 1
		}
		end := min(len(im.Visible), start+listHeight)
		groupCounts := map[string]int{}
		if im.GroupBy != "" && im.GroupBy != importGroupNone {
			for _, index := range im.Visible {
				groupCounts[workItemImportGroup(im.Items[index], im.GroupBy)]++
			}
		}
		previousGroup := ""
		for pos := start; pos < end; pos++ {
			item := im.Items[im.Visible[pos]]
			if im.GroupBy != "" && im.GroupBy != importGroupNone {
				group := workItemImportGroup(item, im.GroupBy)
				if group != previousGroup {
					lines = append(lines, m.styles.Heading.Render(importGroupHeading(group, groupCounts[group])))
					previousGroup = group
				}
			}
			ref := "#" + item.IID
			if item.Kind == domain.KindEpic {
				ref = "&" + item.IID
			}
			selection := importSelectionMark(im.Selected[workItemImportKey(item)])
			state := strings.ToUpper(strings.TrimSpace(item.State))
			if state == "" {
				state = "UNKNOWN"
			}
			badge := m.importStateBadge(effectiveImportState(item.ImportState, item.Imported))
			prefix := fmt.Sprintf("%s %-7s ", selection, ref)
			line := prefix + textutil.Truncate(item.Title, max(8, width-lipgloss.Width(prefix)-lipgloss.Width(badge)-3)) + "  " + badge
			project := item.ProjectPath
			if project == "" {
				project = item.Project
			}
			meta := importSecondaryLine(project, state, importDate(item.CreatedAt))
			if len(item.Labels) > 0 {
				meta = importSecondaryLine(meta, strings.Join(item.Labels, ", "))
			}
			if item.BlockedReason != "" {
				meta = importSecondaryLine(meta, item.BlockedReason)
			}
			if item.LocalID != "" {
				meta = importSecondaryLine(meta, "local "+item.LocalID)
			}
			block := line + "\n" + m.styles.Muted.Render("  "+meta)
			if pos == im.Cursor {
				block = m.renderSelectedBlock(block)
			}
			lines = append(lines, block)
		}
	}
	pageState := ""
	if im.SkippedUnmapped > 0 {
		pageState = fmt.Sprintf("%d skipped (unmapped projects)", im.SkippedUnmapped)
	}
	if im.LoadingMore {
		pageState = importSecondaryLine(pageState, "loading more…")
	} else if im.HasNextPage {
		pageState = importSecondaryLine(pageState, "more available")
	} else {
		pageState = importSecondaryLine(pageState, "end")
	}
	footerPairs := []string{"enter", "import/refresh", "f", "facets", "/", "search", "d", "details", "?", "help", "esc", "cancel"}
	if im.Kind == domain.KindIssue || im.Kind == domain.KindEpic {
		footerPairs = []string{"space", "select", "a", "all visible", "enter", "import selected", "n", "actionable", "g", "group", "f", "facets", "/", "search", "d", "details", "?", "help", "esc", "cancel"}
		if im.Kind == domain.KindEpic {
			footerPairs = append(footerPairs, "c", "children")
		}
	}
	if im.HasNextPage && !im.LoadingMore {
		footerPairs = append([]string{"m", "load more"}, footerPairs...)
	}
	footer := m.hints(width, footerPairs...)
	lines = append(lines, "", m.renderImportSummary(len(im.Items), len(im.Visible), im.selectedCount(), pageState, width), textutil.TruncateANSI(footer, width))
	return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
}

func (m Model) listRecentWorkItemsCmd(kind domain.Kind) tea.Cmd {
	return m.listRecentWorkItemsPageCmd(kind, "", false)
}

func (m Model) listRecentWorkItemsPageCmd(kind domain.Kind, after string, appendPage bool) tea.Cmd {
	cfg, remoteName := m.cfg, m.remote
	index := m.portfolioIndex
	snapshot := portfoliosync.Snapshot{Items: map[string]portfoliosync.SnapshotItem{}}
	if m.store != nil {
		if loaded, err := m.store.Load(remoteName); err == nil {
			snapshot = loaded
		}
	}
	return func() tea.Msg {
		remoteCfg, ok := cfg.Remotes[remoteName]
		if !ok {
			return workItemImportListMsg{kind: kind, appendPage: appendPage, err: fmt.Errorf("remote %q is not configured", remoteName)}
		}
		if strings.TrimSpace(remoteCfg.GroupPath) == "" {
			return workItemImportListMsg{kind: kind, appendPage: appendPage, err: fmt.Errorf("remote %q has no group_path configured", remoteName)}
		}
		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			return workItemImportListMsg{kind: kind, appendPage: appendPage, err: err}
		}

		entries := make([]workItemImportEntry, 0, 50)
		hasNextPage := false
		endCursor := ""
		skippedUnmapped := 0

		switch kind {
		case domain.KindIssue:
			page, err := client.RecentGroupIssuesPage(context.Background(), remoteCfg.GroupPath, 50, after)
			if err != nil {
				return workItemImportListMsg{
					kind: kind, appendPage: appendPage,
					err: fmt.Errorf("list recent group issues with REST: %w", err),
				}
			}
			hasNextPage = page.HasNextPage
			endCursor = page.EndCursor

			for _, remote := range page.Items {
				entry := workItemImportEntry{
					Kind:        domain.KindIssue,
					IID:         remote.IID,
					Title:       remote.Title,
					State:       remote.State,
					CreatedAt:   remote.CreatedAt,
					UpdatedAt:   remote.UpdatedAt,
					WebURL:      remote.WebURL,
					Labels:      append([]string(nil), remote.Labels...),
					Project:     remote.ProjectName,
					ProjectPath: remote.ProjectPath,
				}
				var project *domain.Project
				if index != nil {
					project = index.ProjectByGitLabPath(remote.ProjectPath)
				}
				if project == nil {
					entry.ImportState = importItemBlocked
					entry.BlockedReason = "Import project " + remote.ProjectPath + " first."
					entries = append(entries, entry)
					continue
				}
				entry.ProjectID, entry.Project, entry.ProjectPath = project.ID, project.Name, project.GitLab.Path
				if local := index.ItemByRemoteIID(project.ID, remote.IID, domain.KindIssue); local != nil {
					entry.Imported = true
					entry.LocalID = local.ID
					entry.ImportState, entry.Diffs = workItemTUIImportState(local, snapshot.Items[local.ID], entry.Title, entry.State, entry.UpdatedAt)
				} else {
					entry.ImportState = importItemNew
				}
				entries = append(entries, entry)
			}

		case domain.KindEpic:
			page, err := client.RecentGroupWorkItemsPage(context.Background(), remoteCfg.GroupPath, "EPIC", 30, after)
			if err != nil {
				return workItemImportListMsg{
					kind: kind, appendPage: appendPage,
					err: fmt.Errorf("list recent epics with GraphQL: %w", err),
				}
			}
			hasNextPage = page.HasNextPage
			endCursor = page.EndCursor

			for _, remote := range page.Items {
				entry := workItemImportEntry{
					Kind:      domain.KindEpic,
					IID:       remote.IID,
					Title:     remote.Title,
					State:     remote.State,
					CreatedAt: remote.CreatedAt,
					UpdatedAt: remote.UpdatedAt,
					WebURL:    remote.WebURL,
				}
				if index != nil {
					if local := index.ItemByRemoteIID("", remote.IID, domain.KindEpic); local != nil {
						entry.Imported = true
						entry.LocalID = local.ID
						entry.ImportState, entry.Diffs = workItemTUIImportState(local, snapshot.Items[local.ID], entry.Title, entry.State, entry.UpdatedAt)
					}
				}
				if entry.ImportState == "" {
					entry.ImportState = importItemNew
				}
				entries = append(entries, entry)
			}

		default:
			return workItemImportListMsg{
				kind: kind, appendPage: appendPage,
				err: fmt.Errorf("unsupported recent import kind %q", kind),
			}
		}

		return workItemImportListMsg{
			kind:            kind,
			items:           entries,
			appendPage:      appendPage,
			hasNextPage:     hasNextPage,
			endCursor:       endCursor,
			skippedUnmapped: skippedUnmapped,
		}
	}
}

func (m Model) importRecentWorkItemCmd(entry workItemImportEntry, withChildren bool) tea.Cmd {
	cfg, remoteName := m.cfg, m.remote
	return func() tea.Msg {
		remoteCfg, ok := cfg.Remotes[remoteName]
		if !ok {
			return workItemImportedMsg{kind: entry.Kind, err: fmt.Errorf("remote %q is not configured", remoteName)}
		}
		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			return workItemImportedMsg{kind: entry.Kind, err: err}
		}
		imp := portfolioimport.NewGitLab(
			client,
			markdown.New(cfg),
			markdown.NewProjectRepository(cfg),
			markdown.NewMilestoneRepository(cfg),
		)
		opts := portfolioimport.GitLabOptions{
			RemoteName: remoteName,
			GroupPath:  remoteCfg.GroupPath,
			Update:     entry.Imported,
		}
		var results []portfolioimport.Result
		switch entry.Kind {
		case domain.KindIssue:
			opts.ProjectID = entry.ProjectID
			opts.ProjectPath = entry.ProjectPath
			results, err = imp.ImportIssue(context.Background(), entry.IID, opts)
		case domain.KindEpic:
			opts.WithChildren = withChildren
			results, err = imp.ImportEpic(context.Background(), entry.IID, opts)
		default:
			err = fmt.Errorf("unsupported import kind %q", entry.Kind)
		}
		if err != nil {
			return workItemImportedMsg{kind: entry.Kind, err: err}
		}

		localID := entry.LocalID
		title := entry.Title
		for _, result := range results {
			if result.Kind == entry.Kind && result.LocalID != "" {
				localID = result.LocalID
				title = result.Title
				break
			}
		}
		return workItemImportedMsg{
			id: localID, title: title, kind: entry.Kind, refreshed: entry.Imported,
		}
	}
}

func (m Model) importRecentWorkItemsCmd(entries []workItemImportEntry, withChildren bool) tea.Cmd {
	cfg, remoteName := m.cfg, m.remote
	entries = append([]workItemImportEntry(nil), entries...)
	kind := domain.KindIssue
	if len(entries) > 0 {
		kind = entries[0].Kind
	}

	return func() tea.Msg {
		remoteCfg, ok := cfg.Remotes[remoteName]
		if !ok {
			results := make([]importBatchItemResult, 0, len(entries))
			err := fmt.Errorf("remote %q is not configured", remoteName)
			for _, entry := range entries {
				results = append(results, importBatchItemResult{Entry: entry, Err: err})
			}
			return workItemsImportedMsg{
				kind: kind, failed: len(entries), results: results, withChildren: withChildren, err: err,
			}
		}
		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			results := make([]importBatchItemResult, 0, len(entries))
			for _, entry := range entries {
				results = append(results, importBatchItemResult{Entry: entry, Err: err})
			}
			return workItemsImportedMsg{kind: kind, failed: len(entries), results: results, withChildren: withChildren, err: err}
		}

		imp := portfolioimport.NewGitLab(
			client,
			markdown.New(cfg),
			markdown.NewProjectRepository(cfg),
			markdown.NewMilestoneRepository(cfg),
		)
		msg := workItemsImportedMsg{kind: kind, withChildren: withChildren}
		failures := make([]string, 0)

		for _, entry := range entries {
			opts := portfolioimport.GitLabOptions{
				RemoteName:   remoteName,
				GroupPath:    remoteCfg.GroupPath,
				Update:       entry.Imported,
				ProjectID:    entry.ProjectID,
				ProjectPath:  entry.ProjectPath,
				WithChildren: withChildren,
			}
			var results []portfolioimport.Result
			var err error
			switch entry.Kind {
			case domain.KindIssue:
				results, err = imp.ImportIssue(context.Background(), entry.IID, opts)
			case domain.KindEpic:
				results, err = imp.ImportEpic(context.Background(), entry.IID, opts)
			default:
				err = fmt.Errorf("unsupported import kind %q", entry.Kind)
			}
			if err != nil {
				msg.failed++
				msg.results = append(msg.results, importBatchItemResult{Entry: entry, Err: err})
				failures = append(failures, fmt.Sprintf("%s%s: %v", importWorkItemReference(entry), entry.IID, err))
				continue
			}

			localID := entry.LocalID
			for _, result := range results {
				if result.Kind == entry.Kind && result.LocalID != "" {
					localID = result.LocalID
					break
				}
			}
			msg.count++
			if entry.Imported {
				msg.refreshed++
			}
			if msg.firstID == "" {
				msg.firstID = localID
			}
			msg.results = append(msg.results, importBatchItemResult{Entry: entry, LocalID: localID, Refreshed: entry.Imported})
			msg.succeeded = append(msg.succeeded, workItemImportKey(entry))
		}

		if len(failures) > 0 {
			msg.err = fmt.Errorf("%d %s failed: %s", len(failures), importKindPlural(kind), strings.Join(failures, "; "))
		}
		return msg
	}
}

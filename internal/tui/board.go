package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/example/portfolio-cli/internal/domain"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

type boardColumn struct {
	Name  string
	Items []*domain.WorkItem
}

func (m Model) boardStatusesCmd() tea.Cmd {
	cfg, remoteName := m.cfg, m.remote
	return func() tea.Msg {
		remoteCfg, ok := cfg.Remotes[remoteName]
		if !ok {
			return boardStatusesMsg{err: fmt.Errorf("remote %q is not configured", remoteName)}
		}
		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			return boardStatusesMsg{err: err}
		}
		statuses, err := client.AllowedStatuses(context.Background())
		return boardStatusesMsg{statuses: statuses, err: err}
	}
}

func (m *Model) ensureBoardMilestone() {
	if m.boardMilestone != "" {
		for _, ms := range m.milestones {
			if ms.ID == m.boardMilestone {
				return
			}
		}
	}
	for _, ms := range m.milestones {
		if strings.EqualFold(ms.State, "active") {
			m.boardMilestone = ms.ID
			m.boardColumn, m.boardCursor = 0, 0
			return
		}
	}
	if len(m.milestones) > 0 {
		m.boardMilestone = m.milestones[0].ID
	}
	m.boardColumn, m.boardCursor = 0, 0
}

func (m *Model) cycleBoardMilestone() {
	if len(m.milestones) == 0 {
		m.status = "No milestones"
		return
	}
	m.ensureBoardMilestone()
	idx := 0
	for i, ms := range m.milestones {
		if ms.ID == m.boardMilestone {
			idx = i
			break
		}
	}
	idx = (idx + 1) % len(m.milestones)
	m.boardMilestone = m.milestones[idx].ID
	m.boardColumn, m.boardCursor = 0, 0
	m.status = "Board milestone: " + m.milestones[idx].Title
}

func (m Model) boardMilestoneItem() *domain.Milestone {
	for _, ms := range m.milestones {
		if ms.ID == m.boardMilestone {
			return ms
		}
	}
	return nil
}

func (m Model) boardStatusNames() []string {
	seen := map[string]bool{}
	var out []string
	for _, st := range m.boardStatuses {
		name := strings.TrimSpace(st.Name)
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		out = append(out, name)
	}
	// Stable fallback/order for offline use and GitLab 18.x defaults.
	for _, name := range []string{"To do", "In progress", "Done", "Won't do", "Duplicate"} {
		key := strings.ToLower(name)
		if !seen[key] {
			seen[key] = true
			out = append(out, name)
		}
	}
	return out
}

func (m Model) boardColumns() []boardColumn {
	names := m.boardStatusNames()
	cols := make([]boardColumn, len(names))
	index := map[string]int{}
	for i, name := range names {
		cols[i].Name = name
		index[strings.ToLower(name)] = i
	}
	for _, issue := range m.issues {
		if milestoneIDForRef(m.milestones, issue.Milestone) != m.boardMilestone {
			continue
		}
		row := m.workItemRow(issue, 0, false, false)
		if !m.rowMatchesFilters(row, m.filters, "") || !rowMatchesQuery(row, m.query) {
			continue
		}
		status := strings.TrimSpace(issue.Status)
		if status == "" {
			status = "To do"
		}
		idx, ok := index[strings.ToLower(status)]
		if !ok {
			idx = len(cols)
			index[strings.ToLower(status)] = idx
			cols = append(cols, boardColumn{Name: status})
		}
		cols[idx].Items = append(cols[idx].Items, issue)
	}
	for i := range cols {
		sort.SliceStable(cols[i].Items, func(a, b int) bool {
			return strings.ToLower(cols[i].Items[a].Title) < strings.ToLower(cols[i].Items[b].Title)
		})
	}
	return cols
}

func (m *Model) boardMoveColumn(delta int) {
	cols := m.boardColumns()
	if len(cols) == 0 {
		return
	}
	m.boardColumn = (m.boardColumn + delta + len(cols)) % len(cols)
	if m.boardCursor >= len(cols[m.boardColumn].Items) {
		m.boardCursor = max(0, len(cols[m.boardColumn].Items)-1)
	}
}

func (m *Model) boardMoveVertical(delta int) {
	cols := m.boardColumns()
	if m.boardColumn < 0 || m.boardColumn >= len(cols) || len(cols[m.boardColumn].Items) == 0 {
		m.boardCursor = 0
		return
	}
	m.boardCursor += delta
	if m.boardCursor < 0 {
		m.boardCursor = 0
	}
	if m.boardCursor >= len(cols[m.boardColumn].Items) {
		m.boardCursor = len(cols[m.boardColumn].Items) - 1
	}
}

func (m Model) boardSelectedIssue() *domain.WorkItem {
	cols := m.boardColumns()
	if m.boardColumn < 0 || m.boardColumn >= len(cols) {
		return nil
	}
	items := cols[m.boardColumn].Items
	if m.boardCursor < 0 || m.boardCursor >= len(items) {
		return nil
	}
	return items[m.boardCursor]
}

func (m Model) boardSelectedRow() (row, bool) {
	item := m.boardSelectedIssue()
	if item == nil {
		return row{}, false
	}
	return m.workItemRow(item, 0, false, false), true
}

func (m Model) moveBoardIssueStatusCmd() tea.Cmd {
	item := m.boardSelectedIssue()
	if item == nil {
		return nil
	}
	statuses := m.boardStatusNames()
	current := 0
	for i, name := range statuses {
		if strings.EqualFold(name, item.Status) {
			current = i
			break
		}
	}
	next := statuses[(current+1)%len(statuses)]
	id := item.ID
	return func() tea.Msg {
		fresh, err := m.itemsRepo.Find(domain.KindIssue, id)
		if err != nil {
			return editResultMsg{Err: err}
		}
		fresh.Status = next
		fresh.UpdatedAt = time.Now().UTC()
		if err := m.itemsRepo.Save(fresh); err != nil {
			return editResultMsg{Err: err}
		}
		return editResultMsg{ID: fresh.ID, Kind: fresh.Kind, Title: fresh.Title, Path: fresh.Path}
	}
}

func (m Model) renderBoard(width, height int) string {
	ms := m.boardMilestoneItem()
	if ms == nil {
		return m.styles.ActivePanel.Width(max(20, width-2)).Height(height).Render(
			m.styles.Muted.Render("No milestone selected. Create/import a milestone first."),
		)
	}
	cols := m.boardColumns()
	if len(cols) == 0 {
		return m.styles.ActivePanel.Width(max(20, width-2)).Height(height).Render(
			m.styles.Title.Render(ms.Title) + "\n\n" + m.styles.Muted.Render("No statuses available."),
		)
	}

	total, closed := 0, 0
	for _, c := range cols {
		for _, item := range c.Items {
			total++
			if strings.EqualFold(item.State, "closed") ||
				strings.EqualFold(item.Status, "done") ||
				strings.EqualFold(item.Status, "won't do") ||
				strings.EqualFold(item.Status, "duplicate") {
				closed++
			}
		}
	}
	progress := 0
	if total > 0 {
		progress = closed * 100 / total
	}
	header := m.styles.Title.Render("◆ "+ms.Title) +
		m.styles.Muted.Render(fmt.Sprintf("   %d issues · %d%% terminal", total, progress))
	if summary := m.filterSummary(m.filters); summary != "" {
		header += "\n" + m.styles.Muted.Render("Filters: "+summary+"  [F clear]")
	}
	if strings.TrimSpace(m.query) != "" {
		header += "\n" + m.styles.Muted.Render("Search: "+m.query+"  [esc clear]")
	}

	// Responsive horizontal window: use as many columns as remain readable.
	visibleCount := 1
	switch {
	case width >= 170:
		visibleCount = 4
	case width >= 125:
		visibleCount = 3
	case width >= 85:
		visibleCount = 2
	}
	visibleCount = min(visibleCount, len(cols))
	start := m.boardColumn
	if start+visibleCount > len(cols) {
		start = max(0, len(cols)-visibleCount)
	}
	gap := visibleCount - 1
	colWidth := max(24, (width-gap)/visibleCount-2)
	bodyHeight := max(5, height-4-strings.Count(header, "\n"))

	rendered := make([]string, 0, visibleCount)
	for ci := start; ci < start+visibleCount; ci++ {
		col := cols[ci]
		titleStyle := m.styles.Heading
		if ci == m.boardColumn {
			titleStyle = m.styles.ActiveTab
		}
		lines := []string{
			titleStyle.Render(strings.ToUpper(col.Name) + fmt.Sprintf("  %d", len(col.Items))),
			strings.Repeat("─", max(4, colWidth-2)),
		}
		if len(col.Items) == 0 {
			lines = append(lines, m.styles.Muted.Render("No issues"))
		}
		for ii, issue := range col.Items {
			project := m.boardProjectName(issue.Project)
			epic := m.boardEpicName(issue.Parent)
			title := truncate(issue.Title, max(8, colWidth-4))
			title = m.stateTitleStyle(issue.State).Render(title)
			card := title
			if project != "" {
				card += "\n" + m.styles.Muted.Render("  "+project)
			}
			if epic != "" {
				card += "\n" + m.styles.Epic.Render("  ◈ "+truncate(epic, max(8, colWidth-6)))
			}
			if ci == m.boardColumn && ii == m.boardCursor {
				card = m.styles.SelectedBackground.Inline(true).Render("▌ " + card)
			} else {
				card = "  " + card
			}
			lines = append(lines, card, "")
		}
		content := cropLinesFrom(strings.Join(lines, "\n"), 0, bodyHeight)
		rendered = append(rendered, m.styles.Panel.Width(colWidth).Height(bodyHeight).Render(content))
	}

	footer := m.styles.FooterKey.Render("h/l") + " status  " +
		m.styles.FooterKey.Render("j/k") + " issue  " +
		m.styles.FooterKey.Render("f") + " filters  " +
		m.styles.FooterKey.Render("M") + " milestone  " +
		m.styles.FooterKey.Render("m") + " move status  " +
		m.styles.FooterKey.Render("e") + " edit  " +
		m.styles.FooterKey.Render("n") + " new issue"
	return lipgloss.JoinVertical(lipgloss.Left, header, lipgloss.JoinHorizontal(lipgloss.Top, rendered...), footer)
}

func (m Model) boardProjectName(id string) string {
	for _, p := range m.projects {
		if p.ID == id {
			return p.Name
		}
	}
	return id
}

func (m Model) boardEpicName(ref string) string {
	if ref == "" {
		return ""
	}
	for _, e := range m.epics {
		if e.ID == ref || e.Slug == ref || strings.EqualFold(e.Title, ref) {
			return e.Title
		}
	}
	return ref
}

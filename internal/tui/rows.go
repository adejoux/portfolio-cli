package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/portfolio"
)

type row struct {
	ID                string
	Kind              domain.Kind
	Title             string
	Depth             int
	Expandable        bool
	Expanded          bool
	Path              string
	Description       string
	State             string
	Status            string
	Weight            *int
	Project           string
	Parent            string
	Milestone         string
	Template          string
	Labels            []string
	Assignees         []string
	Owners            []string
	DependsOn         []string
	StartDate         string
	DueDate           string
	OpenCount         int
	ClosedCount       int
	ChildCount        int
	CreatedAt         time.Time
	UpdatedAt         time.Time
	RemoteRef         string
	RemoteURL         string
	Action            portfoliosync.Action
	Fields            []string
	Diffs             []portfoliosync.FieldDiff
	Local             *portfoliosync.ItemState
	RemoteState       *portfoliosync.ItemState
	BlockedReason     string
	BlockedHint       string
	BlockedDependency string
	BlockedReference  string
	Synthetic         bool
	CollectionAction  portfoliosync.CollectionAction
	CollectionKind    portfoliosync.CollectionKind
	CollectionID      string
}

func (m *Model) rebuildRows() {
	var rows []row
	switch m.page {
	case PagePortfolio:
		rows = m.portfolioRows()
	case PageEpics:
		rows = m.epicRows()
	case PageIssues:
		rows = m.issueRows()
	case PageMilestones:
		rows = m.milestoneRows()
	case PageProjects:
		rows = m.projectRows()
	case PageSync:
		rows = m.syncRows()
	case PageBoard:
		rows = nil
	}
	rows = m.filterRows(rows, m.filters, m.query)
	m.rows = rows
	if m.cursor >= len(m.rows) {
		m.cursor = max(0, len(m.rows)-1)
	}
}

func (m Model) portfolioRows() []row {
	tree, err := portfolio.Build(m.epics, m.issues, portfolio.BuildOptions{IncludeClosed: true})
	if err != nil {
		return []row{{Title: "Invalid hierarchy: " + err.Error(), Synthetic: true}}
	}
	var out []row
	seenIssues := map[string]bool{}
	var walk func(*portfolio.EpicNode, int)
	walk = func(n *portfolio.EpicNode, depth int) {
		key := "epic:" + n.Epic.ID
		expanded := m.expandedValue(key, true) || m.filters.Active() || strings.TrimSpace(m.query) != "" || m.filterPanel != nil
		hasChildren := len(n.Children)+len(n.Issues) > 0
		r := m.workItemRow(n.Epic, depth, hasChildren, expanded)
		r.ChildCount = len(n.Children)
		r.OpenCount, r.ClosedCount = m.epicIssueCounts(n.Epic.ID)
		out = append(out, r)
		if !expanded {
			return
		}
		for _, child := range n.Children {
			walk(child, depth+1)
		}
		for _, issue := range n.Issues {
			seenIssues[issue.ID] = true
			out = append(out, m.workItemRow(issue, depth+1, false, false))
		}
	}
	for _, root := range tree.Roots {
		walk(root, 0)
	}
	var orphan []*domain.WorkItem
	for _, issue := range m.issues {
		if !seenIssues[issue.ID] {
			orphan = append(orphan, issue)
		}
	}
	if len(orphan) > 0 {
		key := "synthetic:orphan"
		expanded := m.expandedValue(key, true) || m.filters.Active() || strings.TrimSpace(m.query) != "" || m.filterPanel != nil
		out = append(out, row{ID: key, Title: "Unparented issues", Expandable: true, Expanded: expanded, Synthetic: true})
		if expanded {
			for _, issue := range orphan {
				out = append(out, m.workItemRow(issue, 1, false, false))
			}
		}
	}
	return out
}

func (m Model) epicRows() []row {
	tree, err := portfolio.Build(m.epics, nil, portfolio.BuildOptions{IncludeClosed: true})
	if err != nil {
		return []row{{Title: "Invalid epic hierarchy: " + err.Error(), Synthetic: true}}
	}
	var out []row
	var walk func(*portfolio.EpicNode, int)
	walk = func(n *portfolio.EpicNode, depth int) {
		key := "epics-view:" + n.Epic.ID
		expanded := m.expandedValue(key, true) || m.filters.Active() || strings.TrimSpace(m.query) != "" || m.filterPanel != nil
		hasChildren := len(n.Children) > 0
		r := m.workItemRow(n.Epic, depth, hasChildren, expanded)
		r.ChildCount = len(n.Children)
		r.OpenCount, r.ClosedCount = m.epicIssueCounts(n.Epic.ID)
		out = append(out, r)
		if !expanded {
			return
		}
		for _, child := range n.Children {
			walk(child, depth+1)
		}
	}
	for _, root := range tree.Roots {
		walk(root, 0)
	}
	return out
}

func (m Model) issueRows() []row {
	out := make([]row, 0, len(m.issues))
	for _, issue := range m.issues {
		out = append(out, m.workItemRow(issue, 0, false, false))
	}
	sort.SliceStable(out, func(i, j int) bool {
		return rowUpdatedBefore(out[i], out[j])
	})
	return out
}

func (m Model) issueBelongsToEpic(issue *domain.WorkItem, epicID string) bool {
	if issue == nil || strings.TrimSpace(epicID) == "" {
		return false
	}
	parent := strings.TrimSpace(issue.Parent)
	seen := map[string]bool{}
	for parent != "" && !seen[parent] {
		seen[parent] = true
		epic := m.findWorkItem(parent)
		if epic == nil || epic.Kind != domain.KindEpic {
			return false
		}
		if epic.ID == epicID {
			return true
		}
		parent = strings.TrimSpace(epic.Parent)
	}
	return false
}

func (m Model) epicIssueCounts(epicID string) (int, int) {
	open, closed := 0, 0
	for _, issue := range m.issues {
		if !m.issueBelongsToEpic(issue, epicID) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(issue.State), "closed") {
			closed++
		} else {
			open++
		}
	}
	return open, closed
}

func (m Model) milestoneRows() []row {
	milestones := append([]*domain.Milestone(nil), m.milestones...)
	sort.SliceStable(milestones, func(i, j int) bool {
		if milestones[i].UpdatedAt != milestones[j].UpdatedAt {
			if milestones[i].UpdatedAt.IsZero() {
				return false
			}
			if milestones[j].UpdatedAt.IsZero() {
				return true
			}
			return milestones[i].UpdatedAt.After(milestones[j].UpdatedAt)
		}
		return strings.ToLower(milestones[i].Title) < strings.ToLower(milestones[j].Title)
	})
	var out []row
	for _, milestone := range milestones {
		key := "milestone:" + milestone.ID
		var children []*domain.WorkItem
		for _, item := range append(append([]*domain.WorkItem{}, m.epics...), m.issues...) {
			if item.Milestone == milestone.ID || item.Milestone == milestone.Slug || strings.EqualFold(item.Milestone, milestone.Title) {
				children = append(children, item)
			}
		}
		expanded := m.expandedValue(key, true) || m.filters.Active() || strings.TrimSpace(m.query) != "" || m.filterPanel != nil
		r := milestoneRow(milestone, 0, len(children) > 0, expanded, m.remote)
		r.OpenCount, r.ClosedCount = workItemStateCounts(children)
		out = append(out, r)
		if expanded {
			sort.SliceStable(children, func(i, j int) bool {
				return children[i].UpdatedAt.After(children[j].UpdatedAt)
			})
			for _, item := range children {
				out = append(out, m.workItemRow(item, 1, false, false))
			}
		}
	}
	return out
}

func (m Model) projectRows() []row {
	projects := append([]*domain.Project(nil), m.projects...)
	sort.SliceStable(projects, func(i, j int) bool {
		if projects[i].UpdatedAt != projects[j].UpdatedAt {
			if projects[i].UpdatedAt.IsZero() {
				return false
			}
			if projects[j].UpdatedAt.IsZero() {
				return true
			}
			return projects[i].UpdatedAt.After(projects[j].UpdatedAt)
		}
		return strings.ToLower(projects[i].Name) < strings.ToLower(projects[j].Name)
	})
	var out []row
	for _, project := range projects {
		key := "project:" + project.ID
		var issues []*domain.WorkItem
		for _, issue := range m.issues {
			if issue.Project == project.ID {
				issues = append(issues, issue)
			}
		}
		expanded := m.expandedValue(key, true) || m.filters.Active() || strings.TrimSpace(m.query) != "" || m.filterPanel != nil
		remoteURL := m.gitLabProjectURL(project)
		open, closed := workItemStateCounts(issues)
		out = append(out, row{ID: project.ID, Title: project.Name, Kind: "project", Description: project.Description, Path: project.Path, Project: project.ID, Labels: project.Defaults.Labels, Assignees: project.Defaults.Assignees, Owners: project.Owners, CreatedAt: project.CreatedAt, UpdatedAt: project.UpdatedAt, RemoteRef: project.GitLab.Path, RemoteURL: remoteURL, Expandable: len(issues) > 0, Expanded: expanded, OpenCount: open, ClosedCount: closed})
		if expanded {
			sort.SliceStable(issues, func(i, j int) bool {
				return issues[i].UpdatedAt.After(issues[j].UpdatedAt)
			})
			for _, issue := range issues {
				out = append(out, m.workItemRow(issue, 1, false, false))
			}
		}
	}
	return out
}

func workItemStateCounts(items []*domain.WorkItem) (int, int) {
	open, closed := 0, 0
	for _, item := range items {
		if item != nil && strings.EqualFold(strings.TrimSpace(item.State), "closed") {
			closed++
		} else if item != nil {
			open++
		}
	}
	return open, closed
}

func (m *Model) setExpanded(value bool) {
	r, ok := m.selected()
	if !ok || !r.Expandable {
		return
	}
	key := expansionKey(r)
	m.expanded[key] = value
	m.rebuildRows()
}

func (m *Model) resolveSelected(policy portfoliosync.ConflictPolicy) {
	r, ok := m.selected()
	if !ok || r.Action != portfoliosync.ActionConflict {
		m.status = "Select a conflict first"
		return
	}
	m.resolutions[r.ID] = policy
	m.status = fmt.Sprintf("Conflict %s: %s wins", r.ID, map[portfoliosync.ConflictPolicy]string{portfoliosync.ConflictLocal: "local", portfoliosync.ConflictRemote: "GitLab"}[policy])
}

func (m Model) selected() (row, bool) {
	if m.page == PageBoard {
		return m.boardSelectedRow()
	}
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return row{}, false
	}
	return m.rows[m.cursor], true
}

func (m Model) expandedValue(key string, defaultValue bool) bool {
	v, ok := m.expanded[key]
	if !ok {
		return defaultValue
	}
	return v
}

func (m Model) workItemRow(item *domain.WorkItem, depth int, expandable, expanded bool) row {
	ref := item.Remotes[m.remote]
	return row{
		ID: item.ID, Kind: item.Kind, Title: item.Title, Depth: depth,
		Expandable: expandable, Expanded: expanded,
		Path: item.Path, Description: item.Description, State: item.State,
		Status: item.Status, Weight: item.Weight, Project: item.Project, Parent: item.Parent,
		Milestone: item.Milestone, Template: item.Template,
		Labels: item.Labels, Assignees: item.Assignees, DependsOn: item.DependsOn,
		CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
		RemoteRef: ref.Reference,
		RemoteURL: m.gitLabWorkItemURL(item, ref),
	}
}

func (m Model) findProject(id string) *domain.Project {
	for _, project := range m.projects {
		if project.ID == id {
			return project
		}
	}
	return nil
}

func milestoneRow(item *domain.Milestone, depth int, expandable, expanded bool, remote string) row {
	ref := item.Remotes[remote]
	return row{ID: item.ID, Kind: domain.KindMilestone, Title: item.Title, Depth: depth, Expandable: expandable, Expanded: expanded, Path: item.Path, Description: item.Description, State: item.State, StartDate: item.StartDate, DueDate: item.DueDate, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt, RemoteRef: ref.Reference, RemoteURL: ref.URL}
}

func expansionKey(r row) string {
	if r.Synthetic {
		return r.ID
	}
	return string(r.Kind) + ":" + r.ID
}

func (m Model) findWorkItem(id string) *domain.WorkItem {
	for _, item := range append(append([]*domain.WorkItem{}, m.epics...), m.issues...) {
		if item.ID == id {
			return item
		}
	}
	return nil
}

func (m Model) findMilestone(id string) *domain.Milestone {
	for _, item := range m.milestones {
		if item.ID == id {
			return item
		}
	}
	return nil
}

package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/adejoux/portfolio-cli/internal/service"
	"github.com/adejoux/tuikit/textutil"
)

type projectImportEntry struct {
	Remote        gitlabremote.Project
	Imported      bool
	LocalID       string
	ImportState   importItemState
	Diffs         []importFieldDiff
	BlockedReason string
}

type projectImportModel struct {
	Items     []projectImportEntry
	Visible   []int
	Cursor    int
	Query     string
	Searching bool
	Facets    importFilterState
}

func (m Model) loadGitLabProjectsCmd() tea.Cmd {
	cfg, remoteName := m.cfg, m.remote
	return func() tea.Msg {
		remoteCfg, ok := cfg.Remotes[remoteName]
		if !ok {
			return projectCacheMsg{err: fmt.Errorf("remote %q is not configured", remoteName)}
		}
		now := time.Now()
		if strings.TrimSpace(remoteCfg.GroupPath) == "" {
			return projectCacheMsg{err: fmt.Errorf("remote %q has no group_path configured", remoteName)}
		}
		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			return projectCacheMsg{err: err}
		}
		projects, err := client.ListGroupProjects(context.Background(), remoteCfg.GroupPath)
		if err != nil {
			return projectCacheMsg{err: err}
		}
		// The list stays usable even when it cannot be saved.
		_ = saveProjectCache(cfg.Storage.Root, remoteName, remoteCfg.GroupPath, projects, now)
		return projectCacheMsg{projects: projects, savedAt: now}
	}
}

func (m *Model) openProjectImportBrowser() {
	localByPath := map[string]*domain.Project{}
	for _, project := range m.projects {
		if project.GitLab.Path != "" && (project.GitLab.Remote == "" || project.GitLab.Remote == m.remote) {
			localByPath[project.GitLab.Path] = project
		}
	}
	items := make([]projectImportEntry, 0, len(m.gitlabProjects))
	for _, remote := range m.gitlabProjects {
		entry := projectImportEntry{Remote: remote}
		local := localByPath[remote.PathWithNamespace]
		if local != nil {
			entry.Imported = true
			entry.LocalID = local.ID
		}
		entry.ImportState, entry.Diffs = projectTUIImportState(local, remote.Name, remote.Description)
		items = append(items, entry)
	}
	m.projectImport = &projectImportModel{
		Items:  items,
		Facets: importFilterState{Filters: m.savedImportFilters(importFilterProjects)},
	}
	m.importHelp, m.importDetails = false, false
	m.projectImport.rebuild()
}

func (m *projectImportModel) rebuild() {
	m.Visible = m.Visible[:0]
	scores := map[int]int{}
	for idx, item := range m.Items {
		score, queryMatch := projectImportSearchScore(item, m.Query)
		if queryMatch && importItemMatchesFilters(m.Facets.Filters, "", func(key FilterKey) []string {
			return projectImportFilterValues(item, key)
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
			updatedA, updatedB := projectImportUpdatedAt(a), projectImportUpdatedAt(b)
			if !updatedA.Equal(updatedB) {
				if updatedA.IsZero() {
					return false
				}
				if updatedB.IsZero() {
					return true
				}
				return updatedA.After(updatedB)
			}
			return strings.ToLower(a.Remote.Name) < strings.ToLower(b.Remote.Name)
		})
	} else {
		sort.SliceStable(m.Visible, func(i, j int) bool {
			a, b := m.Items[m.Visible[i]], m.Items[m.Visible[j]]
			if updatedA, updatedB := projectImportUpdatedAt(a), projectImportUpdatedAt(b); !updatedA.Equal(updatedB) {
				if updatedA.IsZero() {
					return false
				}
				if updatedB.IsZero() {
					return true
				}
				return updatedA.After(updatedB)
			}
			return strings.ToLower(a.Remote.Name) < strings.ToLower(b.Remote.Name)
		})
	}
	if m.Cursor >= len(m.Visible) {
		m.Cursor = max(0, len(m.Visible)-1)
	}
}

func (m Model) handleProjectImportKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	im := m.projectImport
	if im == nil {
		return m, nil
	}
	key := msg.String()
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
		m.projectImport = nil
		m.importHelp, m.importDetails = false, false
		m.status = "Project import cancelled"
	case "d":
		if len(im.Visible) > 0 {
			m.importDetails = true
		}
	case "j", "down":
		if im.Cursor < len(im.Visible)-1 {
			im.Cursor++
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
	case "n":
		return m, m.toggleUnimportedImport(importFilterProjects)
	case "r":
		if cmd := m.refreshProjectListCmd(true); cmd != nil {
			m.status = "Refreshing GitLab projects…"
			return m, cmd
		}
		m.status = "GitLab projects are already being refreshed"
	case "F", "shift+f":
		im.Facets.Filters = FilterSet{}
		im.Cursor = 0
		im.rebuild()
		m.rememberImportFilters(importFilterProjects, im.Facets.Filters)
		m.status = "Import filters cleared"
	case "enter":
		if len(im.Visible) == 0 {
			m.status = "No GitLab project selected"
			return m, nil
		}
		entry := im.Items[im.Visible[im.Cursor]]
		m.busy = true
		if entry.Imported {
			m.status = "Refreshing project " + entry.Remote.Name + "…"
		} else {
			m.status = "Importing project " + entry.Remote.Name + "…"
		}
		return m, m.importCachedProjectCmd(entry)
	}
	return m, nil
}

func (m Model) renderProjectImport(width, height int) string {
	im := m.projectImport
	if im == nil {
		return ""
	}
	if m.importHelp {
		return m.renderImportHelp(importFilterProjects, im.Facets.Panel != nil, width, height)
	}
	if im.Facets.Panel != nil {
		return m.renderImportFilterPanel(importFilterProjects, width, height)
	}
	if m.importDetails {
		return m.renderProjectImportDetails(width, height)
	}
	lines := m.renderImportHeader(
		"Import GitLab projects",
		"Projects from the configured group and its subgroups.",
		importFilterProjects, -1, im.Searching, im.Query, im.Facets.Filters, width,
	)
	listHeight := max(1, (height-len(lines)-3)/2)
	if len(im.Visible) == 0 {
		lines = append(lines, m.styles.Muted.Render("No matching GitLab projects"))
	} else {
		start := 0
		if im.Cursor >= listHeight {
			start = im.Cursor - listHeight + 1
		}
		end := min(len(im.Visible), start+listHeight)
		for pos := start; pos < end; pos++ {
			entry := im.Items[im.Visible[pos]]
			line := entry.Remote.PathWithNamespace
			if entry.Remote.Name != "" && entry.Remote.Name != entry.Remote.Path {
				line += "  " + entry.Remote.Name
			}
			badge := m.importStateBadge(effectiveImportState(entry.ImportState, entry.Imported))
			line = textutil.TruncateANSI(line, max(10, width-lipgloss.Width(badge)-3)) + "  " + badge
			meta := importSecondaryLine(importDate(entry.Remote.LastActivityAt))
			if entry.LocalID != "" {
				meta = importSecondaryLine(meta, "local "+entry.LocalID)
			}
			block := line + "\n" + m.styles.Muted.Render("  "+meta)
			if pos == im.Cursor {
				block = m.renderSelectedBlock(block)
			}
			lines = append(lines, block)
		}
	}
	footer := m.hints(width, "enter", "import/refresh", "n", "actionable", "f", "facets", "/", "search", "d", "details", "?", "help", "esc", "cancel")
	lines = append(lines, "", m.renderImportSummary(len(im.Items), len(im.Visible), -1, "", width), footer)
	return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
}

func (m Model) importCachedProjectCmd(entry projectImportEntry) tea.Cmd {
	cfg, remoteName := m.cfg, m.remote
	return func() tea.Msg {
		repo := markdown.NewProjectRepository(cfg)
		id := entry.LocalID
		if id == "" {
			id = service.Slug(entry.Remote.Name)
		}
		existing, findErr := repo.Find(id)
		if findErr == nil && !entry.Imported {
			return projectImportedMsg{err: fmt.Errorf("project ID %q already exists with another GitLab mapping", id)}
		}
		now := time.Now().UTC()
		project := existing
		if findErr != nil {
			project = &domain.Project{ID: id, CreatedAt: now}
		}
		project.Name = entry.Remote.Name
		project.Description = entry.Remote.Description
		project.GitLab = domain.ProjectGitLab{Remote: remoteName, Path: entry.Remote.PathWithNamespace}
		project.UpdatedAt = now
		if err := repo.Save(project); err != nil {
			return projectImportedMsg{err: err}
		}
		return projectImportedMsg{id: project.ID, title: project.Name, refreshed: entry.Imported}
	}
}

package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/adejoux/tuikit/textutil"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	portfolioimport "github.com/adejoux/portfolio-cli/internal/importer"
	"github.com/adejoux/portfolio-cli/internal/markdown"
)

type milestoneImportEntry struct {
	Remote        gitlabremote.Milestone
	Imported      bool
	LocalID       string
	ImportState   importItemState
	Diffs         []importFieldDiff
	BlockedReason string
}

type milestoneImportModel struct {
	Items     []milestoneImportEntry
	Visible   []int
	Cursor    int
	Query     string
	Searching bool
	Facets    importFilterState
}

func (m *milestoneImportModel) rebuild() {
	m.Visible = m.Visible[:0]
	now := time.Now()
	scores := map[int]int{}
	for idx, item := range m.Items {
		score, queryMatch := milestoneImportSearchScore(item, m.Query)
		if queryMatch && importItemMatchesFilters(m.Facets.Filters, "", func(key FilterKey) []string {
			return milestoneImportFilterValues(item, key, now)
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
			updatedA, updatedB := milestoneImportUpdatedAt(a), milestoneImportUpdatedAt(b)
			if !updatedA.Equal(updatedB) {
				if updatedA.IsZero() {
					return false
				}
				if updatedB.IsZero() {
					return true
				}
				return updatedA.After(updatedB)
			}
			return strings.ToLower(a.Remote.Title) < strings.ToLower(b.Remote.Title)
		})
	} else {
		sort.SliceStable(m.Visible, func(i, j int) bool {
			a, b := m.Items[m.Visible[i]], m.Items[m.Visible[j]]
			updatedA, updatedB := milestoneImportUpdatedAt(a), milestoneImportUpdatedAt(b)
			if !updatedA.Equal(updatedB) {
				if updatedA.IsZero() {
					return false
				}
				if updatedB.IsZero() {
					return true
				}
				return updatedA.After(updatedB)
			}
			return strings.ToLower(a.Remote.Title) < strings.ToLower(b.Remote.Title)
		})
	}
	if m.Cursor >= len(m.Visible) {
		m.Cursor = max(0, len(m.Visible)-1)
	}
}

func (m Model) handleMilestoneImportKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	im := m.milestoneImport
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
			text := msg.Key().Text
			if text != "" {
				im.Query += text
				im.rebuild()
			}
		}
		return m, nil
	}

	switch key {
	case "esc":
		m.milestoneImport = nil
		m.importHelp, m.importDetails = false, false
		m.status = "Milestone import cancelled"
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
		return m, m.toggleUnimportedImport(importFilterMilestones)
	case "F", "shift+f":
		im.Facets.Filters = FilterSet{}
		im.Cursor = 0
		im.rebuild()
		m.rememberImportFilters(importFilterMilestones, im.Facets.Filters)
		m.status = "Import filters cleared"
	case "enter":
		if len(im.Visible) == 0 {
			m.status = "No milestone selected"
			return m, nil
		}
		entry := im.Items[im.Visible[im.Cursor]]
		m.busy = true
		if entry.Imported {
			m.status = fmt.Sprintf("Refreshing GitLab milestone %%%d…", entry.Remote.IID)
		} else {
			m.status = fmt.Sprintf("Importing GitLab milestone %%%d…", entry.Remote.IID)
		}
		return m, m.importMilestoneCmd(entry)
	}
	return m, nil
}

func (m Model) renderMilestoneImport(width, height int) string {
	im := m.milestoneImport
	if im == nil {
		return ""
	}
	if m.importHelp {
		return m.renderImportHelp(importFilterMilestones, im.Facets.Panel != nil, width, height)
	}
	if im.Facets.Panel != nil {
		return m.renderImportFilterPanel(importFilterMilestones, width, height)
	}
	if m.importDetails {
		return m.renderMilestoneImportDetails(width, height)
	}
	lines := m.renderImportHeader(
		"Import GitLab milestones",
		"Milestones from the configured group.",
		importFilterMilestones, -1, im.Searching, im.Query, im.Facets.Filters, width,
	)
	listHeight := max(1, (height-len(lines)-3)/2)
	if len(im.Visible) == 0 {
		lines = append(lines, m.styles.Muted.Render("No matching GitLab milestones"))
	} else {
		start := 0
		if im.Cursor >= listHeight {
			start = im.Cursor - listHeight + 1
		}
		end := min(len(im.Visible), start+listHeight)
		for pos := start; pos < end; pos++ {
			entry := im.Items[im.Visible[pos]]
			badge := m.importStateBadge(effectiveImportState(entry.ImportState, entry.Imported))
			prefix := fmt.Sprintf("%%%d  ", entry.Remote.IID)
			line := prefix + textutil.Truncate(entry.Remote.Title, max(8, width-lipgloss.Width(prefix)-lipgloss.Width(badge)-3)) + "  " + badge
			meta := importSecondaryLine(strings.ToUpper(entry.Remote.State), entry.Remote.DueDate)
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

func (m Model) listImportableMilestonesCmd() tea.Cmd {
	cfg, remoteName := m.cfg, m.remote
	local := append([]*domain.Milestone{}, m.milestones...)
	return func() tea.Msg {
		remoteCfg, ok := cfg.Remotes[remoteName]
		if !ok {
			return milestoneImportListMsg{err: fmt.Errorf("remote %q is not configured", remoteName)}
		}
		if strings.TrimSpace(remoteCfg.GroupPath) == "" {
			return milestoneImportListMsg{err: fmt.Errorf("remote %q has no group_path configured", remoteName)}
		}
		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			return milestoneImportListMsg{err: err}
		}
		imp := portfolioimport.NewMilestoneGitLab(client, markdown.NewMilestoneRepository(cfg))
		items, err := imp.List(context.Background(), remoteCfg.GroupPath)
		if err != nil {
			return milestoneImportListMsg{err: err}
		}
		linked := map[string]*domain.Milestone{}
		for _, m := range local {
			if ref, ok := m.Remotes[remoteName]; ok {
				if ref.ID != "" {
					linked[ref.ID] = m
				}
				if ref.IID != "" {
					linked["iid:"+ref.IID] = m
				}
			}
		}
		entries := make([]milestoneImportEntry, 0, len(items))
		for _, rm := range items {
			entry := milestoneImportEntry{Remote: rm}
			localMilestone := linked[fmt.Sprint(rm.ID)]
			if localMilestone == nil {
				localMilestone = linked["iid:"+fmt.Sprint(rm.IID)]
			}
			if localMilestone != nil {
				entry.Imported = true
				entry.LocalID = localMilestone.ID
			}
			entry.ImportState, entry.Diffs = milestoneTUIImportState(localMilestone, rm.Title, rm.State, rm.Description, rm.StartDate, rm.DueDate)
			entries = append(entries, entry)
		}
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].Remote.DueDate == entries[j].Remote.DueDate {
				return entries[i].Remote.Title < entries[j].Remote.Title
			}
			if entries[i].Remote.DueDate == "" {
				return false
			}
			if entries[j].Remote.DueDate == "" {
				return true
			}
			return entries[i].Remote.DueDate < entries[j].Remote.DueDate
		})
		return milestoneImportListMsg{items: entries}
	}
}

func (m Model) importMilestoneCmd(entry milestoneImportEntry) tea.Cmd {
	cfg, remoteName := m.cfg, m.remote
	return func() tea.Msg {
		remoteCfg, ok := cfg.Remotes[remoteName]
		if !ok {
			return milestoneImportedMsg{err: fmt.Errorf("remote %q is not configured", remoteName)}
		}
		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			return milestoneImportedMsg{err: err}
		}
		imp := portfolioimport.NewMilestoneGitLab(client, markdown.NewMilestoneRepository(cfg))
		local, _, err := imp.ImportRemote(remoteName, entry.Remote, entry.Imported, false)
		if err != nil {
			return milestoneImportedMsg{err: err}
		}
		return milestoneImportedMsg{id: local.ID, title: local.Title, refreshed: entry.Imported}
	}
}

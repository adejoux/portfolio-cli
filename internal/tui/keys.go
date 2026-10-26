package tui

import (
	"fmt"
	"unicode/utf8"

	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

func (m *Model) switchPage(page Page) {
	if m.page == page {
		return
	}
	if m.viewStates == nil {
		m.viewStates = map[Page]viewState{}
	}
	m.viewStates[m.page] = viewState{
		Cursor:       m.cursor,
		Query:        m.query,
		DetailOffset: m.detailOffset,
		Filters:      m.filters.Clone(),
		FilterModes:  m.filterModes.Clone(),
	}
	m.page = page
	state := m.viewStates[page]
	m.cursor = state.Cursor
	m.query = state.Query
	m.detailOffset = state.DetailOffset
	m.filters = state.Filters.Clone()
	m.filterModes = state.FilterModes.Clone()
	if m.filters == nil {
		m.filters = FilterSet{}
	}
	if m.filterModes == nil {
		m.filterModes = FilterModes{}
	}
	m.searching = false
	m.filterPanel = nil
	m.detailView = false
	m.diffView = false
	m.rebuildRows()
}

func (m *Model) showIssuesForEpic(epicID string) {
	m.switchPage(PageIssues)
	m.cursor = 0
	m.query = ""
	if m.filters == nil {
		m.filters = FilterSet{}
	}
	m.filters[FilterEpic] = []string{epicID}
	m.rebuildRows()
	if epic := m.findWorkItem(epicID); epic != nil {
		m.status = "Issues for epic: " + epic.Title
	}
}

func (m Model) openNewIssueFromSelection() (tea.Model, tea.Cmd) {
	form, err := m.newIssueFromSelectionForm()
	if err != nil {
		m.err = err
		m.status = "Cannot create an issue here"
		return m, nil
	}
	m.err = nil
	m.detailView = false
	m.createForm = form
	_ = prepareCreateForm(form)
	m.status = form.Title
	return m, nil
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if r := m.syncRun; r != nil {
		switch {
		case !r.Hidden && r.done():
			switch msg.String() {
			case "enter", "esc", "q", "space":
				m.syncRun = nil
			}
			return m, nil
		case !r.Hidden:
			if msg.String() == "esc" {
				r.Hidden = true
			}
			if msg.String() == "ctrl+c" {
				return m, tea.Quit
			}
			return m, nil
		case msg.String() == "p":
			r.Hidden = false
			return m, nil
		}
	}
	if m.shortcutHelp != nil {
		return m.handleShortcutHelpKey(msg)
	}
	if msg.String() == "f1" || (msg.String() == "?" && !m.searching && m.createForm == nil && m.filterPanel == nil && m.projectImport == nil && m.workItemImport == nil && m.milestoneImport == nil) {
		m.shortcutHelp = &shortcutHelp{}
		return m, nil
	}
	if m.filterPanel != nil {
		return m.handleFilterKey(msg)
	}
	if m.syncConfirm != nil {
		return m.handleSyncConfirmKey(msg)
	}
	if m.deleteDialog != nil {
		return m.handleDeleteDialogKey(msg)
	}
	if m.projectImport != nil {
		return m.handleProjectImportKey(msg)
	}
	if m.workItemImport != nil {
		return m.handleWorkItemImportKey(msg)
	}
	if m.milestoneImport != nil {
		return m.handleMilestoneImportKey(msg)
	}
	if m.justCreated != nil {
		return m.handleCreatedKey(msg)
	}
	if m.createForm != nil {
		return m.handleCreateKey(msg)
	}
	key := msg.String()
	if m.detailView {
		switch key {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "esc":
			m.detailView = false
			m.detailOffset = 0
		case "ctrl+d", "pgdown":
			m.detailOffset += max(1, m.height/3)
		case "ctrl+u", "pgup":
			m.detailOffset = max(0, m.detailOffset-max(1, m.height/3))
		case "ctrl+y":
			return m.synthesizeSelectedEpic()
		case "e":
			if m.page == PageProjects && m.remote != "" && !m.projectCacheLoaded {
				m.pendingProjectForm = "edit"
				m.busy = true
				m.err = nil
				m.status = "Loading GitLab projects for path completion…"
				return m, m.loadGitLabProjectsCmd()
			}
			form, err := m.newContextualEditForm()
			if err != nil {
				m.err = err
				m.status = "Cannot edit here"
				return m, nil
			}
			m.err = nil
			m.createForm = form
			_ = prepareCreateForm(form)
			m.status = form.Title
		case "E", "shift+e":
			if r, ok := m.selected(); ok && r.Path != "" {
				return m, editorCmd(r.Path)
			}
		case "N", "shift+n":
			if m.page == PageMilestones || m.page == PageProjects {
				return m.openNewIssueFromSelection()
			}
		case "o":
			return m, m.openSelectedInBrowser()
		}
		return m, nil
	}
	if m.searching {
		switch key {
		case "esc":
			m.searching = false
			m.query = ""
			m.rebuildRows()
		case "enter":
			m.searching = false
			m.status = fmt.Sprintf("Filter: %s", m.query)
		case "backspace":
			if len(m.query) > 0 {
				_, size := utf8.DecodeLastRuneInString(m.query)
				m.query = m.query[:len(m.query)-size]
				m.rebuildRows()
			}
		default:
			if len(key) == 1 && key >= " " {
				m.query += key
				m.rebuildRows()
			}
		}
		return m, nil
	}

	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "1":
		m.switchPage(PagePortfolio)
	case "2":
		m.switchPage(PageEpics)
	case "3":
		m.switchPage(PageIssues)
	case "4":
		m.switchPage(PageMilestones)
	case "5":
		m.switchPage(PageProjects)
	case "6":
		m.switchPage(PageSync)
	case "7":
		m.switchPage(PageBoard)
		if m.boardKindValue() == domain.KindEpic {
			m.status = "Epic board"
		} else {
			m.status = "Issue board"
		}
		if m.remote != "" && len(m.boardStatuses) == 0 {
			m.busy = true
			return m, m.boardStatusesCmd()
		}
	case "j", "down":
		if m.page == PageBoard {
			m.boardMoveVertical(1)
		} else if m.cursor < len(m.rows)-1 {
			m.cursor++
			m.detailOffset = 0
		}
	case "k", "up":
		if m.page == PageBoard {
			m.boardMoveVertical(-1)
		} else if m.cursor > 0 {
			m.cursor--
			m.detailOffset = 0
		}
	case "ctrl+d", "pgdown":
		m.detailOffset += max(1, m.height/3)
	case "ctrl+u", "pgup":
		m.detailOffset = max(0, m.detailOffset-max(1, m.height/3))
	case "g", "home":
		m.cursor = 0
	case "G", "shift+g", "end":
		if len(m.rows) > 0 {
			m.cursor = len(m.rows) - 1
		}
	case "h", "left":
		if m.page == PageBoard {
			m.boardMoveColumn(-1)
		} else {
			m.setExpanded(false)
		}
	case "enter":
		if m.page == PageBoard {
			if item := m.boardSelectedItem(); item != nil {
				m.detailView = true
				m.detailOffset = 0
			}
		} else if m.page == PageSync {
			if _, ok := m.selected(); ok {
				m.diffView = true
				m.detailOffset = 0
			}
		} else {
			if r, ok := m.selected(); ok && !r.Synthetic {
				m.detailView = true
				m.detailOffset = 0
			}
		}
	case "v":
		if m.page == PageEpics {
			if r, ok := m.selected(); ok && r.Kind == domain.KindEpic {
				m.showIssuesForEpic(r.ID)
			}
		}
	case "l", "right":
		if m.page == PageBoard {
			m.boardMoveColumn(1)
		} else if m.page == PageSync && key == "l" {
			if m.busy {
				m.status = "Wait for the current sync operation to finish"
				return m, nil
			}
			resolved := m.resolveSyncSelection(portfoliosync.ConflictLocal)
			if resolved == 0 {
				resolved = m.forceSyncSelection(portfoliosync.SourceLocal)
			}
			if resolved == 0 {
				m.status = "Select one or more sync items first"
			} else {
				m.status = fmt.Sprintf("%d item(s): force local → GitLab", resolved)
			}
		} else {
			m.setExpanded(true)
		}
	case "r":
		if m.page == PageSync {
			if m.busy {
				m.status = "Wait for the current sync operation to finish"
				return m, nil
			}
			resolved := m.resolveSyncSelection(portfoliosync.ConflictRemote)
			if resolved == 0 {
				resolved = m.forceSyncSelection(portfoliosync.SourceGitLab)
			}
			if resolved == 0 {
				m.status = "Select one or more sync items first"
			} else {
				m.status = fmt.Sprintf("%d item(s): force GitLab → local", resolved)
			}
		} else {
			m.status = "Reloading local files"
			return m, m.loadCmd()
		}
	case "R", "shift+r":
		if m.page == PageSync {
			if m.remote == "" {
				m.err = fmt.Errorf("no remote configured")
				return m, nil
			}
			if m.busy {
				m.status = "Wait for the current sync operation to finish"
				return m, nil
			}
			m.busy = true
			m.syncExecution = map[string]syncExecutionState{}
			m.status = "Building full sync verification…"
			return m, m.beginFullSyncPlan()
		}
		m.status = "Reloading local files"
		return m, m.loadCmd()
	case "u":
		if m.page == PageProjects || m.page == PageMilestones || m.page == PageEpics {
			if m.remote == "" {
				m.err = fmt.Errorf("no remote configured")
				m.status = "Cannot refresh collection"
				return m, nil
			}
			r, ok := m.selected()
			if !ok {
				m.status = "Select a project, milestone, or epic first"
				return m, nil
			}
			kind := portfoliosync.CollectionProject
			if m.page == PageProjects {
				if string(r.Kind) != "project" {
					m.status = "Select the project row, not one of its issues"
					return m, nil
				}
			} else if m.page == PageMilestones {
				kind = portfoliosync.CollectionMilestone
				if r.Kind != domain.KindMilestone {
					m.status = "Select the milestone row, not one of its issues"
					return m, nil
				}
			} else {
				kind = portfoliosync.CollectionEpic
				if r.Kind != domain.KindEpic {
					m.status = "Select an epic row, not one of its issues"
					return m, nil
				}
			}
			m.busy = true
			m.status = fmt.Sprintf("Refreshing %s %s from GitLab…", kind, r.ID)
			return m, m.collectionRefreshCmd(kind, r.ID)
		}
	case "/":
		m.searching = true
		m.query = ""
	case "f":
		m.filterPanel = &filterPanel{Draft: m.filters.Clone(), Modes: m.filterModes.Clone()}
		m.status = "Edit filters"
	case "F", "shift+f":
		m.filters = FilterSet{}
		m.cursor, m.boardColumn, m.boardCursor = 0, 0, 0
		m.rebuildRows()
		m.status = "Filters cleared"
	case "esc":
		if m.diffView {
			m.diffView = false
			m.detailOffset = 0
		} else if m.query != "" {
			m.query = ""
			m.rebuildRows()
		}
	case "d":
		if m.page == PageSync {
			if _, ok := m.selected(); ok {
				m.diffView = true
				m.detailOffset = 0
			}
		}
	case "D", "shift+d":
		if m.page == PageSync {
			if m.busy {
				m.status = "Wait for the current sync operation to finish"
				return m, nil
			}
			if !m.detachSelectedSyncDependency() {
				m.status = "Select a blocked parent or milestone dependency first"
			}
		}
		if m.page == PageIssues || m.page == PageEpics || m.page == PagePortfolio {
			return m.openDeleteDialog()
		}
	case "X", "shift+x":
		if m.page == PageSync {
			if m.busy {
				m.status = "Wait for the current sync operation to finish"
				return m, nil
			}
			return m.openMissingItemDialog()
		}
	case " ", "space":
		if m.page == PageSync {
			if m.busy {
				m.status = "Wait for the current sync operation to finish"
				return m, nil
			}
			m.toggleSyncSelection()
		}
	case "A", "shift+a":
		if m.page == PageSync {
			if m.busy {
				m.status = "Wait for the current sync operation to finish"
				return m, nil
			}
			m.selectAllVisibleSyncRows()
		}
	case "x":
		if m.page == PageSync {
			if m.busy {
				m.status = "Wait for the current sync operation to finish"
				return m, nil
			}
			m.syncSelected = map[string]bool{}
			m.status = "Sync selection cleared"
		}
	case "a":
		if m.page == PageSync {
			if m.busy {
				m.status = "Wait for the current sync operation to finish"
				return m, nil
			}
			request := m.buildSyncBatch(false)
			if request.readyCount() == 0 {
				m.status = m.syncNothingReadyMessage(request)
				return m, nil
			}
			if len(m.syncSelected) > 0 || request.readyCount() > 1 {
				m.syncConfirm = &request
				m.status = fmt.Sprintf("Review %d selected sync item(s)", request.readyCount())
				return m, nil
			}
			return m, m.beginSyncBatch(request)
		}
	case "tab":
		if m.page == PageBoard {
			m.toggleBoardKind()
			return m, nil
		}
	case "H", "shift+h":
		if m.page == PageBoard {
			return m, m.moveBoardItemStatusCmd(-1)
		}
	case "L", "shift+l":
		if m.page == PageBoard {
			return m, m.moveBoardItemStatusCmd(1)
		}
	case "m":
		if m.page == PageBoard {
			return m, m.moveBoardItemStatusCmd(1)
		}
		if m.page == PageSync {
			if r, ok := m.selected(); ok && r.Action == portfoliosync.ActionBlocked {
				form, err := m.newContextualEditForm()
				if err != nil {
					m.err = err
					m.status = "Cannot resolve milestone here"
					return m, nil
				}
				m.err = nil
				m.createForm = form
				_ = prepareCreateForm(form)
				m.status = "Resolve milestone dependency"
				return m, nil
			}
		}
	case "i":
		if m.remote == "" {
			m.err = fmt.Errorf("no remote configured")
			m.status = "Cannot import"
			return m, nil
		}
		switch m.page {
		case PageIssues:
			m.busy = true
			m.err = nil
			m.status = "Loading recent GitLab issues…"
			return m, m.listRecentWorkItemsCmd(domain.KindIssue)
		case PageEpics:
			m.busy = true
			m.err = nil
			m.status = "Loading recent GitLab epics…"
			return m, m.listRecentWorkItemsCmd(domain.KindEpic)
		case PageMilestones:
			m.busy = true
			m.err = nil
			m.status = "Loading GitLab milestones…"
			return m, m.listImportableMilestonesCmd()
		case PageProjects:
			if !m.projectCacheLoaded {
				m.pendingProjectForm = "import"
				m.busy = true
				m.err = nil
				m.status = "Loading GitLab projects…"
				return m, m.loadGitLabProjectsCmd()
			}
			m.openProjectImportBrowser()
			m.status = fmt.Sprintf("Loaded %d GitLab projects", len(m.gitlabProjects))
		default:
			m.err = fmt.Errorf("import is available from Issues, Epics, Milestones and Projects")
			m.status = "Cannot import here"
		}
	case "I", "shift+i":
		if m.remote == "" {
			m.err = fmt.Errorf("no remote configured")
			m.status = "Cannot import"
			return m, nil
		}
		if m.page == PageProjects && !m.projectCacheLoaded {
			m.pendingProjectForm = "direct-import"
			m.busy = true
			m.err = nil
			m.status = "Loading GitLab projects for path completion…"
			return m, m.loadGitLabProjectsCmd()
		}
		form, err := m.newContextualImportForm()
		if err != nil {
			m.err = err
			m.status = "Cannot import here"
			return m, nil
		}
		m.err = nil
		m.createForm = form
		_ = prepareCreateForm(form)
		m.logInfo("direct import form opened", "page", int(m.page), "kind", form.Kind, "project", form.Project)
		m.status = form.Title
	case "n":
		if m.page == PageProjects && m.remote != "" && !m.projectCacheLoaded {
			m.pendingProjectForm = "new"
			m.busy = true
			m.err = nil
			m.status = "Loading GitLab projects for path completion…"
			return m, m.loadGitLabProjectsCmd()
		}
		form, err := m.newContextualCreateForm()
		if err != nil {
			m.err = err
			m.status = "Cannot create here"
			return m, nil
		}
		m.err = nil
		m.createForm = form
		_ = prepareCreateForm(form)
		m.status = form.Title
	case "ctrl+y":
		return m.synthesizeSelectedEpic()
	case "N", "shift+n":
		if m.page == PageMilestones || m.page == PageProjects {
			return m.openNewIssueFromSelection()
		}
	case "e":
		if m.page == PageProjects && m.remote != "" && !m.projectCacheLoaded {
			m.pendingProjectForm = "edit"
			m.busy = true
			m.err = nil
			m.status = "Loading GitLab projects for path completion…"
			return m, m.loadGitLabProjectsCmd()
		}
		form, err := m.newContextualEditForm()
		if err != nil {
			m.err = err
			m.status = "Cannot edit here"
			return m, nil
		}
		m.err = nil
		m.createForm = form
		_ = prepareCreateForm(form)
		m.status = form.Title
	case "E", "shift+e":
		if r, ok := m.selected(); ok && r.Path != "" {
			return m, editorCmd(r.Path)
		}
	case "o":
		return m, m.openSelectedInBrowser()
	case "s":
		if m.remote == "" {
			m.err = fmt.Errorf("no remote configured")
			return m, nil
		}
		if m.busy {
			m.status = "Wait for the current sync operation to finish"
			return m, nil
		}
		m.busy = true
		m.syncExecution = map[string]syncExecutionState{}
		m.logInfo("sync plan started", "remote", m.remote)
		m.status = "Building remote sync plan…"
		return m, m.beginSyncPlan()
	case "S", "shift+s":
		if m.remote == "" {
			m.err = fmt.Errorf("no remote configured")
			return m, nil
		}
		if m.busy {
			m.status = "Wait for the current sync operation to finish"
			return m, nil
		}
		request := m.buildSyncBatch(true)
		if request.readyCount() == 0 {
			m.status = m.syncNothingReadyMessage(request)
			return m, nil
		}
		m.logInfo("global sync ready", "remote", m.remote, "items", request.readyCount(), "unresolved", request.UnresolvedCount, "blocked", request.BlockedCount)
		m.syncConfirm = &request
		m.status = fmt.Sprintf("Review %d ready sync item(s)", request.readyCount())
	case "?":
		m.status = "1 portfolio · 2 epics · 3 issues · 4 milestones · 5 projects · 6 sync · 7 board · j/k move · Enter details · Tab board kind · H/L board status · / search · n new · e edit · E description · s incremental plan · R full verification · S apply · q quit"
	}
	return m, nil
}

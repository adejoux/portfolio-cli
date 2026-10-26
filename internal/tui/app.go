package tui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/adejoux/portfolio-cli/internal/authoring"
	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/llm"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/adejoux/portfolio-cli/internal/service"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/portfolio-cli/internal/template"
	"github.com/adejoux/portfolio-cli/internal/tuilog"
)

type Page int

const (
	PagePortfolio Page = iota
	PageEpics
	PageIssues
	PageMilestones
	PageProjects
	PageSync
	PageBoard
)

type Options struct {
	ConfigPath string
	Remote     string
	Theme      string
	Markdown   string
	LogFile    string
	Debug      bool
}

type viewState struct {
	Cursor       int
	Query        string
	DetailOffset int
	Filters      FilterSet
	FilterModes  FilterModes
}

type Model struct {
	shortcutHelp *shortcutHelp
	cfg          config.Config
	configPath   string
	remote       string

	itemsRepo     *markdown.Repository
	projectRepo   *markdown.ProjectRepository
	milestoneRepo *markdown.MilestoneRepository
	store         *portfoliosync.Store
	itemService   *service.Service
	authoring     *authoring.Service
	llmStatus     llm.Status

	epics          []*domain.WorkItem
	issues         []*domain.WorkItem
	projects       []*domain.Project
	milestones     []*domain.Milestone
	portfolioIndex *portfoliosync.PortfolioIndex

	page         Page
	rows         []row
	cursor       int
	expanded     map[string]bool
	width        int
	height       int
	status       string
	err          error
	busy         bool
	detailOffset int
	diffView     bool

	searching     bool
	query         string
	filters       FilterSet
	filterModes   FilterModes
	filterPanel   *filterPanel
	importFilters map[importFilterKind]FilterSet
	assigneeNames map[string]string
	importHelp    bool
	importDetails bool
	importReport  *importBatchReport

	syncChanges           []portfoliosync.Change
	collectionChanges     []portfoliosync.CollectionChange
	resolutions           map[string]portfoliosync.ConflictPolicy
	sourceOverrides       map[string]portfoliosync.SyncSource
	dependencyResolutions map[string]portfoliosync.DependencyResolution
	syncSelected          map[string]bool
	syncExecution         map[string]syncExecutionState
	syncConfirm           *syncBatchRequest
	deleteDialog          *deleteDialog
	syncReplanAfterLoad   bool
	syncAppliedAfterLoad  []string
	syncResultStatus      string
	syncErrAfterLoad      error
	syncPlanGeneration    uint64
	syncProgress          *portfoliosync.ProgressEvent
	syncRun               *syncRun

	theme            Theme
	styles           Styles
	markdownMode     MarkdownMode
	markdownRenderer *MarkdownRenderer
	detailView       bool

	createForm                *createForm
	justCreated               *createdItem
	selectAfterLoad           string
	pendingMilestoneRefreshID string
	importResultStatus        string
	importResultErr           error

	milestoneImport *milestoneImportModel
	workItemImport  *workItemImportModel
	projectImport   *projectImportModel

	gitlabProjects     []gitlabremote.Project
	projectCacheLoaded bool
	pendingProjectForm string

	boardKind     domain.Kind
	boardColumn   int
	boardCursor   int
	boardStatuses []gitlabremote.WorkItemStatus

	viewStates map[Page]viewState

	logger *tuilog.Logger
	debug  bool
}

func Run(opts Options) error {
	logger, err := tuilog.Open(opts.LogFile, opts.Debug)
	if err != nil {
		return err
	}
	defer logger.Close()
	logger.Info("TUI starting", "config", opts.ConfigPath, "remote", opts.Remote, "debug", opts.Debug, "log_file", logger.Path())
	if opts.Debug {
		logger.Debug("debug logging enabled", "gitlab_requests", true)
	}
	gitlabremote.SetDefaultDebug(opts.Debug, logger.Writer())
	defer gitlabremote.SetDefaultDebug(false, nil)

	cfg, err := config.Load(opts.ConfigPath)
	if err != nil {
		return err
	}
	markdownMode, err := parseMarkdownMode(opts.Markdown)
	if err != nil {
		return err
	}
	remote, err := selectRemote(cfg, opts.Remote)
	if err != nil && len(cfg.Remotes) > 0 {
		return err
	}

	items := markdown.New(cfg)
	llmClient, llmStatus := llm.New(cfg.LLM)
	projects := markdown.NewProjectRepository(cfg)
	store := portfoliosync.NewStore(cfg.Storage.Root)
	m := Model{
		cfg:                   cfg,
		configPath:            opts.ConfigPath,
		remote:                remote,
		itemsRepo:             items,
		projectRepo:           projects,
		milestoneRepo:         markdown.NewMilestoneRepository(cfg),
		store:                 store,
		itemService:           service.New(items, projects, template.New(cfg)),
		authoring:             authoring.New(cfg, llmClient),
		llmStatus:             llmStatus,
		page:                  PagePortfolio,
		expanded:              map[string]bool{},
		resolutions:           map[string]portfoliosync.ConflictPolicy{},
		sourceOverrides:       map[string]portfoliosync.SyncSource{},
		dependencyResolutions: map[string]portfoliosync.DependencyResolution{},
		syncSelected:          map[string]bool{},
		syncExecution:         map[string]syncExecutionState{},
		viewStates:            map[Page]viewState{},
		filters:               FilterSet{},
		filterModes:           FilterModes{},
		importFilters:         map[importFilterKind]FilterSet{},
		assigneeNames:         map[string]string{},
		status:                "Loading portfolio…",
		theme:                 themeByName(opts.Theme),
		markdownMode:          markdownMode,
		markdownRenderer:      NewMarkdownRenderer(),
		logger:                logger,
		debug:                 opts.Debug,
	}
	m.styles = stylesFor(m.theme)
	_, err = tea.NewProgram(m).Run()
	if err != nil {
		logger.Error("TUI terminated with error", err)
	} else {
		logger.Info("TUI stopped")
	}
	return err
}

func (m Model) logInfo(msg string, args ...any) {
	if m.logger != nil {
		m.logger.Info(msg, args...)
	}
}

func (m Model) logDebug(msg string, args ...any) {
	if m.logger != nil {
		m.logger.Debug(msg, args...)
	}
}

func (m Model) logError(msg string, err error, args ...any) {
	if m.logger != nil {
		m.logger.Error(msg, err, args...)
	}
}

func (m Model) Init() tea.Cmd { return m.loadCmd() }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case loadedMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			m.status = "Load failed"
			return m, nil
		}
		m.epics, m.issues, m.projects, m.milestones = msg.epics, msg.issues, msg.projects, msg.milestones
		allItems := make([]*domain.WorkItem, 0, len(m.epics)+len(m.issues))
		allItems = append(allItems, m.epics...)
		allItems = append(allItems, m.issues...)
		m.portfolioIndex = portfoliosync.NewPortfolioIndex(allItems, m.milestones, m.projects, m.remote)
		m.reloadCachedAssigneeNames()
		m.refreshImportBrowsers()
		m.status = fmt.Sprintf("Loaded %d epics, %d issues, %d milestones", len(m.epics), len(m.issues), len(m.milestones))
		m.err = nil
		m.rebuildRows()
		if m.selectAfterLoad != "" {
			m.selectID(m.selectAfterLoad)
			m.selectAfterLoad = ""
		}
		if m.pendingMilestoneRefreshID != "" {
			id := m.pendingMilestoneRefreshID
			m.pendingMilestoneRefreshID = ""
			m.busy = true
			m.status = "Importing milestone issues from GitLab…"
			return m, m.collectionRefreshCmd(portfoliosync.CollectionMilestone, id)
		}
		if m.importResultStatus != "" {
			m.status, m.err = m.importResultStatus, m.importResultErr
			m.importResultStatus, m.importResultErr = "", nil
		}
		if m.syncAppliedAfterLoad != nil {
			m.removeAppliedSyncRows(m.syncAppliedAfterLoad)
			m.syncAppliedAfterLoad = nil
			m.switchPage(PageSync)
			m.rebuildRows()
			m.pruneSyncSelection()
			if m.syncResultStatus != "" {
				m.status = m.syncResultStatus
				m.syncResultStatus = ""
			}
			// A sync that stopped early is still reported after the reload
			// that shows its partial work.
			m.err, m.syncErrAfterLoad = m.syncErrAfterLoad, nil
			return m, m.refreshAssigneeNamesCmd()
		}
		if m.syncReplanAfterLoad {
			m.syncReplanAfterLoad = false
			m.busy = true
			m.status = "Refreshing sync plan…"
			return m, tea.Batch(m.refreshAssigneeNamesCmd(), m.beginSyncPlan())
		}
		return m, m.refreshAssigneeNamesCmd()
	case assigneeNamesRefreshedMsg:
		if msg.err != nil {
			m.logDebug("could not refresh GitLab assignee names", "error", msg.err)
			return m, nil
		}
		if msg.count > 0 {
			m.logDebug("refreshed GitLab assignee names", "count", msg.count)
			m.reloadCachedAssigneeNames()
			m.refreshAssigneeCompletionFields()
		}
		return m, nil
	case boardStatusesMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			m.status = "Could not load GitLab statuses; using local statuses"
			return m, nil
		}
		m.boardStatuses = msg.statuses
		m.status = fmt.Sprintf("Loaded %d GitLab work item statuses", len(msg.statuses))
		return m, nil
	case syncProgressMsg:
		event := msg.event
		m.syncProgress = &event
		m.status = event.Message
		if msg.run != nil {
			msg.run.apply(event, time.Now())
		}
		return m, waitSyncProgress(msg.run, msg.updates)
	case syncTickMsg:
		if msg.run == nil || msg.run != m.syncRun || msg.run.done() {
			return m, nil
		}
		msg.run.Frame++
		return m, syncTick(msg.run)
	case syncProgressClosedMsg:
		return m, nil
	case syncPlanMsg:
		if msg.generation != m.syncPlanGeneration {
			m.logDebug("ignored stale sync plan", "generation", msg.generation, "current", m.syncPlanGeneration)
			return m, nil
		}
		m.busy = false
		m.syncProgress = nil
		if msg.err != nil {
			m.err = msg.err
			m.logError("sync plan failed", msg.err)
			m.status = "Sync plan failed"
			if r := m.syncRun; r != nil && r.Kind == runPlan {
				if r.Hidden {
					m.syncRun = nil
				} else {
					// Keep the dialog open on the step that failed.
					r.finish(portfoliosync.ApplyResult{}, msg.err, time.Now())
				}
			}
			return m, nil
		}
		if m.syncRun != nil && m.syncRun.Kind == runPlan {
			// The plan itself is the result: show it.
			m.syncRun = nil
		}
		m.syncChanges = msg.changes
		m.collectionChanges = msg.collections
		m.syncExecution = map[string]syncExecutionState{}
		m.switchPage(PageSync)
		m.cursor = 0
		mode := "Incremental sync plan"
		if msg.full {
			mode = "Full sync verification"
		}
		m.status = fmt.Sprintf("%s: %d changes, %d remote candidate(s)", mode, countNonNoop(msg.changes)+len(msg.collections), msg.candidates)
		m.err = nil
		m.rebuildRows()
		m.pruneSyncSelection()
		return m, nil
	case collectionRefreshedMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			m.logError("collection refresh failed", msg.err)
			m.status = "Collection refresh failed"
			return m, nil
		}
		m.err = nil
		m.status = fmt.Sprintf("Refreshed %s %s: %d imported, %d updated, %d pulled, %d blocked, %d failed, %d missing remote", msg.kind, msg.id, msg.result.ImportedMembers, msg.result.Updated, msg.result.Pulled, msg.result.Blocked, msg.result.Failed, msg.result.MissingRemoteMembers)
		m.syncReplanAfterLoad = true
		return m, m.loadCmd()
	case syncApplyMsg:
		m.busy = false
		m.syncProgress = nil
		if m.syncRun != nil {
			if m.syncRun.Hidden {
				// Running in the background: the status bar reports the result.
				m.syncRun = nil
			} else {
				m.syncRun.finish(msg.result, msg.err, time.Now())
			}
		}
		outcomes := syncOutcomeStates(msg.result)
		if msg.err != nil {
			// The run stopped early. Rows it synchronized leave the plan; rows it
			// blocked or failed keep their reason; the error is attributed to the
			// rows it names, or to every row not reached when it names none.
			synced := make(map[string]bool, len(msg.result.SyncedIDs))
			for _, id := range msg.result.SyncedIDs {
				synced[id] = true
			}
			failed := syncFailureRowIDs(msg.request, msg.err)
			applied := []string{}
			failedCount := 0
			for _, id := range msg.request.RowIDs {
				switch state, ok := outcomes[id]; {
				case ok:
					m.syncExecution[id] = state
					failedCount++
				case synced[id]:
					applied = append(applied, id)
				case failed[id]:
					m.syncExecution[id] = syncExecutionState{Status: syncExecutionFailed, Error: msg.err.Error()}
					failedCount++
				default:
					delete(m.syncExecution, id)
				}
			}
			m.err = msg.err
			m.logError("sync apply failed", msg.err)
			m.status = fmt.Sprintf("Sync stopped: %d synced, %d item(s) need attention", len(applied), failedCount)
			if len(applied) == 0 {
				return m, nil
			}
			m.syncResultStatus = m.status
			m.syncErrAfterLoad = msg.err
			m.busy = true
			m.syncReplanAfterLoad = false
			m.syncAppliedAfterLoad = applied
			return m, m.loadCmd()
		}
		applied := []string{}
		for _, id := range msg.request.RowIDs {
			if state, ok := outcomes[id]; ok {
				// Keep the row, its reason and the user's choices so the
				// problem can be fixed and the row synchronized again.
				m.syncExecution[id] = state
				continue
			}
			applied = append(applied, id)
			m.syncExecution[id] = syncExecutionState{Status: syncExecutionSynced}
			delete(m.resolutions, id)
			delete(m.sourceOverrides, id)
			delete(m.dependencyResolutions, id)
			delete(m.syncSelected, id)
		}
		m.syncResultStatus = fmt.Sprintf("Sync applied: %d imported members, %d created, %d updated, %d pulled, %d closed, %d blocked, %d failed, %d missing remote", msg.result.ImportedMembers, msg.result.Created, msg.result.Updated, msg.result.Pulled, msg.result.Closed, msg.result.Blocked, msg.result.Failed, msg.result.MissingRemoteMembers)
		if problems := msg.result.Blocked + msg.result.Failed; problems > 0 {
			m.syncResultStatus += fmt.Sprintf(" · %d row(s) marked BLOCKED/FAILED stay in the plan; select one to see why", problems)
		}
		m.status = m.syncResultStatus
		m.err = nil
		m.busy = true
		m.diffView = false
		m.syncReplanAfterLoad = false
		m.syncAppliedAfterLoad = applied
		return m, m.loadCmd()
	case createResultMsg:
		m.busy = false
		if msg.Err != nil {
			m.err = msg.Err
			if msg.Imported {
				m.logError("import failed", msg.Err)
				m.status = "Import failed"
			} else {
				m.logError("create failed", msg.Err)
				m.status = "Create failed"
			}
			if m.createForm != nil {
				m.createForm.Submitting = false
			}
			return m, nil
		}
		m.err = nil
		m.createForm = nil
		m.justCreated = &createdItem{ID: msg.ID, Kind: msg.Kind, Title: msg.Title, Path: msg.Path}
		m.selectAfterLoad = msg.ID
		if msg.Imported {
			m.logInfo("import completed", "kind", msg.Kind, "id", msg.ID, "title", msg.Title)
			m.status = fmt.Sprintf("Imported %s %s", msg.Kind, msg.Title)
		} else {
			m.status = fmt.Sprintf("Created %s %s", msg.Kind, msg.Title)
		}
		return m, m.loadCmd()
	case llmProgressMsg:
		if m.createForm == nil || m.createForm.Assistant == nil || !m.createForm.Assistant.Busy {
			return m, nil
		}
		a := m.createForm.Assistant
		a.Stage = msg.progress.Stage
		a.Generated = msg.progress.Text
		a.Bytes = msg.progress.Bytes
		if msg.progress.ReasoningBytes > 0 {
			a.Reasoning = msg.progress.Reasoning
			a.ReasoningBytes = msg.progress.ReasoningBytes
		}
		return m, waitLLMEvent(a.Events)
	case llmCancelledMsg:
		return m, nil
	case llmDraftMsg:
		m.busy = false
		if m.createForm == nil || m.createForm.Assistant == nil {
			return m, nil
		}
		m.createForm.Assistant.Busy = false
		if m.createForm.Assistant.Cancel != nil {
			m.createForm.Assistant.Cancel()
			m.createForm.Assistant.Cancel = nil
		}
		m.createForm.Assistant.Events = nil
		if msg.err != nil {
			m.logError("LLM generation failed", msg.err, "stage", m.createForm.Assistant.Stage, "received_bytes", m.createForm.Assistant.Bytes, "elapsed", time.Since(m.createForm.Assistant.Started).String())
			m.createForm.Assistant.Error = msg.err.Error()
			m.err = msg.err
			m.status = "Writing assistant failed"
			return m, nil
		}
		m.createForm.Assistant.Proposal = &msg.proposal
		m.createForm.Assistant.ContextMetadata = msg.context
		m.createForm.Assistant.Warnings = msg.warnings
		m.createForm.Assistant.Error = ""
		m.err = nil
		m.status = "Review the writing proposal"
		return m, nil
	case llmContextMsg:
		if m.createForm == nil || m.createForm.Assistant == nil {
			if msg.preview {
				m.busy = false
			}
			return m, nil
		}
		a := m.createForm.Assistant
		if msg.project == a.ContextProject {
			a.Context, a.ContextChecked = msg.result, true
		}
		if msg.preview {
			m.busy = false
			a.Busy = false
			a.Context = msg.result
			a.ShowContext = true
			m.status = "AGENTS.md context preview"
		}
		return m, nil
	case editResultMsg:
		m.busy = false
		if msg.Err != nil {
			m.err = msg.Err
			m.logError("edit failed", msg.Err)
			m.status = "Edit failed"
			if m.createForm != nil {
				m.createForm.Submitting = false
			}
			return m, nil
		}
		m.err = nil
		m.createForm = nil
		m.selectAfterLoad = msg.ID
		m.logInfo("edit completed", "kind", msg.Kind, "id", msg.ID, "title", msg.Title)
		m.status = fmt.Sprintf("Updated %s %s", msg.Kind, msg.Title)
		return m, m.loadCmd()
	case projectCacheMsg:
		m.busy = false
		action := m.pendingProjectForm
		m.pendingProjectForm = ""
		if msg.err != nil {
			if action == "new" {
				form := m.newProjectForm()
				m.createForm = form
				_ = prepareCreateForm(form)
				m.err = nil
				m.status = "GitLab project cache unavailable; using local path completion"
				return m, nil
			}
			if action == "edit" {
				form, err := m.newContextualEditForm()
				if err != nil {
					m.err = err
					m.status = "Cannot edit project"
					return m, nil
				}
				m.createForm = form
				_ = prepareCreateForm(form)
				m.err = nil
				m.status = "GitLab project cache unavailable; using local path completion"
				return m, nil
			}
			if action == "direct-import" {
				form, err := m.newContextualImportForm()
				if err != nil {
					m.err = err
					m.status = "Cannot import project"
					return m, nil
				}
				m.createForm = form
				_ = prepareCreateForm(form)
				m.err = nil
				m.status = "GitLab project cache unavailable; using local path completion"
				return m, nil
			}
			m.err = msg.err
			m.status = "Could not load GitLab projects"
			return m, nil
		}
		m.gitlabProjects = msg.projects
		m.projectCacheLoaded = true
		m.err = nil

		switch action {
		case "import":
			m.openProjectImportBrowser()
			m.status = fmt.Sprintf("Loaded %d GitLab projects", len(msg.projects))
		case "new":
			form := m.newProjectForm()
			m.createForm = form
			_ = prepareCreateForm(form)
			m.status = form.Title
		case "edit":
			form, err := m.newContextualEditForm()
			if err != nil {
				m.err = err
				m.status = "Cannot edit project"
				return m, nil
			}
			m.createForm = form
			_ = prepareCreateForm(form)
			m.status = form.Title
		case "direct-import":
			form, err := m.newContextualImportForm()
			if err != nil {
				m.err = err
				m.status = "Cannot import project"
				return m, nil
			}
			m.createForm = form
			_ = prepareCreateForm(form)
			m.status = form.Title
		default:
			m.status = fmt.Sprintf("Cached %d GitLab projects", len(msg.projects))
		}
		return m, nil
	case projectImportedMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			m.status = "Project import failed"
			return m, nil
		}
		if m.projectImport == nil {
			m.selectAfterLoad = msg.id
		}
		if msg.refreshed {
			m.status = "Refreshed project " + msg.title
		} else {
			m.status = "Imported project " + msg.title
		}
		m.err = nil
		m.importResultStatus = m.status
		return m, m.loadCmd()
	case workItemImportListMsg:
		m.busy = false
		if msg.err != nil {
			if m.workItemImport != nil {
				m.workItemImport.LoadingMore = false
			}
			m.err = msg.err
			m.status = "GitLab import list failed"
			return m, nil
		}
		if msg.appendPage && m.workItemImport != nil && m.workItemImport.Kind == msg.kind {
			seen := make(map[string]bool, len(m.workItemImport.Items))
			for _, item := range m.workItemImport.Items {
				seen[workItemImportKey(item)] = true
			}
			for _, item := range msg.items {
				key := workItemImportKey(item)
				if !seen[key] {
					m.workItemImport.Items = append(m.workItemImport.Items, item)
					seen[key] = true
				}
			}
			m.workItemImport.HasNextPage = msg.hasNextPage
			m.workItemImport.EndCursor = msg.endCursor
			m.workItemImport.SkippedUnmapped += msg.skippedUnmapped
			m.workItemImport.LoadingMore = false
			m.workItemImport.rebuild()
			m.err = nil
			m.status = m.workItemImport.loadedStatus(msg.kind)
			if len(m.workItemImport.Visible) == 0 && m.workItemImport.HasNextPage && m.workItemImport.AutoLoadRemaining > 0 {
				m.workItemImport.AutoLoadRemaining--
				m.workItemImport.LoadingMore = true
				m.status = "No loaded match; loading another GitLab page…"
				return m, m.listRecentWorkItemsPageCmd(m.workItemImport.Kind, m.workItemImport.EndCursor, true)
			}
			m.workItemImport.AutoLoadRemaining = 0
			return m, nil
		}
		filterKind := importFilterIssues
		if msg.kind == domain.KindEpic {
			filterKind = importFilterEpics
		}
		m.workItemImport = &workItemImportModel{
			Kind: msg.kind, Items: msg.items, WithChildren: true,
			Selected:    make(map[string]bool),
			GroupBy:     importGroupNone,
			HasNextPage: msg.hasNextPage, EndCursor: msg.endCursor,
			Facets:          importFilterState{Filters: m.savedImportFilters(filterKind)},
			SkippedUnmapped: msg.skippedUnmapped,
		}
		m.importHelp, m.importDetails = false, false
		m.workItemImport.rebuild()
		m.err = nil
		m.status = m.workItemImport.loadedStatus(msg.kind)
		if len(m.workItemImport.Visible) == 0 && m.workItemImport.Facets.Filters.Active() && m.workItemImport.HasNextPage {
			m.workItemImport.LoadingMore = true
			m.workItemImport.AutoLoadRemaining = 2
			m.status = "No loaded match; loading more GitLab work items…"
			return m, m.listRecentWorkItemsPageCmd(m.workItemImport.Kind, m.workItemImport.EndCursor, true)
		}
		return m, nil
	case workItemImportedMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			m.status = "GitLab import failed"
			return m, nil
		}
		if m.workItemImport == nil {
			m.selectAfterLoad = msg.id
		}
		if msg.refreshed {
			m.status = fmt.Sprintf("Refreshed %s %s from GitLab", msg.kind, msg.title)
		} else {
			m.status = fmt.Sprintf("Imported %s %s", msg.kind, msg.title)
		}
		m.err = nil
		m.importResultStatus = m.status
		return m, m.loadCmd()
	case workItemsImportedMsg:
		m.busy = false
		m.importReport = &importBatchReport{Kind: msg.kind, Items: msg.results, WithChildren: msg.withChildren}
		if msg.count == 0 && msg.err != nil {
			m.err = msg.err
			m.status = fmt.Sprintf("%s import failed (%d failed)", importKindLabel(msg.kind), msg.failed)
			return m, nil
		}
		if m.workItemImport == nil {
			m.selectAfterLoad = msg.firstID
		} else {
			for _, key := range msg.succeeded {
				delete(m.workItemImport.Selected, key)
			}
		}
		if msg.failed > 0 {
			m.err = msg.err
			m.status = fmt.Sprintf(
				"Imported/refreshed %d %s · %d failed",
				msg.count, importKindPlural(msg.kind), msg.failed,
			)
		} else {
			m.err = nil
			if msg.refreshed > 0 {
				m.status = fmt.Sprintf(
					"Imported/refreshed %d %s (%d refreshed)",
					msg.count, importKindPlural(msg.kind), msg.refreshed,
				)
			} else {
				m.status = fmt.Sprintf("Imported %d %s", msg.count, importKindPlural(msg.kind))
			}
		}
		m.importResultStatus, m.importResultErr = m.status, m.err
		return m, m.loadCmd()
	case milestoneImportListMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			m.status = "Milestone import list failed"
			return m, nil
		}
		m.milestoneImport = &milestoneImportModel{
			Items:  msg.items,
			Facets: importFilterState{Filters: m.savedImportFilters(importFilterMilestones)},
		}
		m.importHelp, m.importDetails = false, false
		m.milestoneImport.rebuild()
		m.err = nil
		m.status = fmt.Sprintf("Loaded %d GitLab milestone(s)", len(msg.items))
		return m, nil
	case milestoneImportedMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			m.status = "Milestone import failed"
			return m, nil
		}
		if m.milestoneImport == nil {
			m.selectAfterLoad = msg.id
		}
		m.pendingMilestoneRefreshID = msg.id
		if msg.refreshed {
			m.status = "Refreshed milestone " + msg.title
		} else {
			m.status = "Imported milestone " + msg.title
		}
		m.err = nil
		m.importResultStatus = m.status
		return m, m.loadCmd()
	case deleteResultMsg:
		return m.handleDeleteResult(msg)
	case editorFinishedMsg:
		if msg.err != nil {
			m.err = msg.err
			m.status = "Editor failed"
			return m, nil
		}
		m.status = "Reloading after editor"
		return m, m.loadCmd()
	case browserOpenedMsg:
		if msg.err != nil {
			m.err = msg.err
			m.status = "Could not open web page"
			return m, nil
		}
		m.err = nil
		m.status = "Opened web page"
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

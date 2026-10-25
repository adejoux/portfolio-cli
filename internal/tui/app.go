package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adejoux/portfolio-cli/internal/authoring"
	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	portfolioimport "github.com/adejoux/portfolio-cli/internal/importer"
	"github.com/adejoux/portfolio-cli/internal/llm"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	"github.com/adejoux/portfolio-cli/internal/portfolio"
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

type milestoneImportListMsg struct {
	items []milestoneImportEntry
	err   error
}

type milestoneImportedMsg struct {
	id        string
	title     string
	refreshed bool
	err       error
}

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

type workItemImportListMsg struct {
	kind            domain.Kind
	items           []workItemImportEntry
	hasNextPage     bool
	endCursor       string
	appendPage      bool
	skippedUnmapped int
	err             error
}

type workItemImportedMsg struct {
	id        string
	title     string
	kind      domain.Kind
	refreshed bool
	err       error
}

type workItemsImportedMsg struct {
	kind         domain.Kind
	count        int
	refreshed    int
	failed       int
	firstID      string
	succeeded    []string
	results      []importBatchItemResult
	withChildren bool
	err          error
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

type projectCacheMsg struct {
	projects []gitlabremote.Project
	err      error
}

type projectImportedMsg struct {
	id        string
	title     string
	refreshed bool
	err       error
}

type boardStatusesMsg struct {
	statuses []gitlabremote.WorkItemStatus
	err      error
}

type loadedMsg struct {
	epics      []*domain.WorkItem
	issues     []*domain.WorkItem
	projects   []*domain.Project
	milestones []*domain.Milestone
	err        error
}

type syncPlanMsg struct {
	changes     []portfoliosync.Change
	collections []portfoliosync.CollectionChange
	generation  uint64
	full        bool
	candidates  int
	err         error
}

type syncApplyMsg struct {
	result  portfoliosync.ApplyResult
	request syncBatchRequest
	err     error
}

type syncProgressMsg struct {
	event   portfoliosync.ProgressEvent
	updates <-chan portfoliosync.ProgressEvent
}

type syncProgressClosedMsg struct{}

type collectionRefreshedMsg struct {
	kind   portfoliosync.CollectionKind
	id     string
	result portfoliosync.ApplyResult
	err    error
}

type editorFinishedMsg struct{ err error }

type browserOpenedMsg struct {
	url string
	err error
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
		if m.syncRun != nil {
			m.syncRun.apply(event, time.Now())
		}
		return m, waitSyncProgress(msg.updates)
	case syncTickMsg:
		if m.syncRun == nil || m.syncRun.done() {
			return m, nil
		}
		m.syncRun.Frame++
		return m, syncTick()
	case syncProgressClosedMsg:
		return m, nil
	case syncPlanMsg:
		if msg.generation != m.syncPlanGeneration {
			m.logDebug("ignored stale sync plan", "generation", msg.generation, "current", m.syncPlanGeneration)
			return m, nil
		}
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			m.logError("sync plan failed", msg.err)
			m.status = "Sync plan failed"
			return m, nil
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
		m.busy = false
		if m.createForm == nil || m.createForm.Assistant == nil {
			return m, nil
		}
		m.createForm.Assistant.Busy = false
		m.createForm.Assistant.Context = msg.result
		m.createForm.Assistant.ShowContext = true
		m.status = "AGENTS.md context preview"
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

func (m Model) loadGitLabProjectsCmd() tea.Cmd {
	cfg, remoteName := m.cfg, m.remote
	return func() tea.Msg {
		remoteCfg, ok := cfg.Remotes[remoteName]
		if !ok {
			return projectCacheMsg{err: fmt.Errorf("remote %q is not configured", remoteName)}
		}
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
		return projectCacheMsg{projects: projects}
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
			line = truncateANSI(line, max(10, width-lipgloss.Width(badge)-3)) + "  " + badge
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
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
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
			line := prefix + truncate(item.Title, max(8, width-lipgloss.Width(prefix)-lipgloss.Width(badge)-3)) + "  " + badge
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
	lines = append(lines, "", m.renderImportSummary(len(im.Items), len(im.Visible), im.selectedCount(), pageState, width), truncateANSI(footer, width))
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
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
			line := prefix + truncate(entry.Remote.Title, max(8, width-lipgloss.Width(prefix)-lipgloss.Width(badge)-3)) + "  " + badge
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
	return cropLinesFrom(strings.Join(lines, "\n"), 0, height)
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

func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "Portfolio"
	return v
}

func (m Model) render() string {
	w := m.width
	if w <= 0 {
		w = 100
	}
	h := m.height
	if h <= 0 {
		h = 30
	}
	bodyH := max(8, h-6)
	header := m.renderHeader(w)

	var body string
	if m.filterPanel != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderFilterPanel(max(18, w-6), bodyH-2))
	} else if m.syncConfirm != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderSyncConfirmation(max(18, w-6), bodyH-2))
	} else if m.page == PageBoard && !m.detailView && m.milestoneImport == nil && m.workItemImport == nil && m.projectImport == nil && m.createForm == nil && m.justCreated == nil {
		body = m.renderBoard(w, bodyH)
	} else if m.projectImport != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderProjectImport(max(18, w-6), bodyH-2))
	} else if m.workItemImport != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderWorkItemImport(max(18, w-6), bodyH-2))
	} else if m.milestoneImport != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderMilestoneImport(max(18, w-6), bodyH-2))
	} else if m.createForm != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderCreateForm(max(18, w-6), bodyH-2))
	} else if m.justCreated != nil {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderCreatedPrompt(max(18, w-6), bodyH-2))
	} else if m.page == PageSync && m.diffView {
		if r, ok := m.selected(); ok {
			body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderDiffView(r, max(18, w-6), bodyH-2))
		} else {
			body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.styles.Muted.Render("Select a sync item"))
		}
	} else if m.detailView {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderDetails(max(18, w-6), bodyH-2))
	} else {
		body = m.styles.ActivePanel.Width(max(20, w-2)).Height(bodyH).Render(m.renderList(max(18, w-6), bodyH-2))
	}
	if m.syncRun != nil && !m.syncRun.Hidden {
		body = overlay(body, m.renderSyncRun(w, bodyH, time.Now()), w, bodyH)
	}
	if m.shortcutHelp != nil {
		// The shortcut dialog floats over the current screen.
		body = overlay(body, m.renderShortcutHelp(w, bodyH), w, bodyH)
	}
	statusBar := m.renderStatusBar(w)
	footer := m.renderFooter(w)
	return lipgloss.JoinVertical(lipgloss.Left, header, body, statusBar, footer)
}

func (m Model) renderHeader(width int) string {
	brand := m.styles.HeaderBrand.Render("Portfolio")
	remote := m.remote
	if remote == "" {
		remote = "local"
	}
	metricText := fmt.Sprintf("%s  │  %d epics  │  %d issues  │  %d milestones", remote, len(m.epics), len(m.issues), len(m.milestones))
	if width < 80 {
		metricText = fmt.Sprintf("%dE %dI %dM", len(m.epics), len(m.issues), len(m.milestones))
	}
	metrics := m.styles.HeaderMetric.Render(metricText)
	state := m.styles.Status.Render("● local")
	if len(m.syncChanges) > 0 {
		if countNonNoop(m.syncChanges) == 0 {
			state = m.styles.Open.Render("● synced")
		} else {
			state = m.styles.Push.Render(fmt.Sprintf("● %d pending", countNonNoop(m.syncChanges)))
		}
	}
	top := brand + "  " + metrics
	gap := max(1, width-lipgloss.Width(top)-lipgloss.Width(state))
	top += strings.Repeat(" ", gap) + state

	tabs := []string{"1 Portfolio", "2 Epics", "3 Issues", "4 Milestones", "5 Projects", "6 Sync", "7 Board"}
	if width < 100 {
		tabs = []string{"1 Port", "2 Epics", "3 Issues", "4 Miles", "5 Proj", "6 Sync", "7 Board"}
	}
	parts := make([]string, len(tabs))
	for i, tab := range tabs {
		style := m.styles.Tab
		if int(m.page) == i {
			style = m.styles.ActiveTab
		}
		parts[i] = style.Render(tab)
	}
	return lipgloss.JoinVertical(
		lipgloss.Left,
		truncateANSI(top, width),
		truncateANSI(strings.Join(parts, " "), width),
	)
}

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

func (m Model) renderDetails(width, height int) string {
	r, ok := m.selected()
	if !ok {
		return m.styles.Muted.Render("Select an item")
	}
	if r.Action == portfoliosync.ActionConflict {
		return m.renderConflictDetails(r, width, height)
	}
	if r.Action == portfoliosync.ActionBlocked {
		return m.renderBlockedDetails(r, width, height)
	}
	var lines []string
	lines = append(lines, m.stateTitleStyle(r.State).Render(truncate(r.Title, max(1, width))), strings.Repeat("─", max(4, min(width, 44))))
	meta := []string{}
	if r.Kind != "" {
		meta = append(meta, m.kindLabel(r.Kind))
	}
	if len(meta) > 0 {
		lines = append(lines, strings.Join(meta, "  "))
	}
	if r.ID != "" {
		lines = append(lines, detailFieldLine("ID  ", r.ID, width, m.styles.Muted))
	}

	planning := []string{}
	if r.Kind == domain.KindIssue && r.Status != "" {
		planning = append(planning, detailFieldLine("Status  ", r.Status, width, m.styles.Muted))
	}
	if r.Weight != nil {
		planning = append(planning, detailFieldLine("Weight  ", strconv.Itoa(*r.Weight), width, m.styles.Muted))
	}
	if r.Milestone != "" {
		milestone := r.Milestone
		if item := m.findMilestone(r.Milestone); item != nil {
			milestone = detailReference(item.Title, item.ID)
		}
		planning = append(planning, detailFieldLine("Milestone  ", milestone, width, m.styles.Muted))
	}
	if r.OpenCount+r.ClosedCount > 0 {
		progress := fmt.Sprintf("%d active / %d done", r.OpenCount, r.ClosedCount)
		planning = append(planning, detailFieldLine("Progress  ", progress, width, m.styles.Muted))
	}
	if r.StartDate != "" {
		planning = append(planning, detailFieldLine("Start  ", r.StartDate, width, m.styles.Muted))
	}
	if r.DueDate != "" {
		planning = append(planning, detailFieldLine("Due  ", r.DueDate, width, m.styles.Muted))
	}
	if !r.CreatedAt.IsZero() {
		planning = append(planning, detailFieldLine("Created  ", formatDetailTime(r.CreatedAt), width, m.styles.Muted))
	}
	if !r.UpdatedAt.IsZero() {
		planning = append(planning, detailFieldLine("Updated  ", formatDetailTime(r.UpdatedAt), width, m.styles.Muted))
	}
	if len(planning) > 0 {
		lines = append(lines, "", m.styles.Heading.Render("Planning"))
		lines = append(lines, planning...)
	}

	relations := []string{}
	if r.Project != "" {
		project := r.Project
		if item := m.findProject(r.Project); item != nil {
			project = detailReference(item.Name, item.ID)
		}
		relations = append(relations, detailFieldLine("Project  ", project, width, m.styles.Muted))
	}
	if r.Parent != "" {
		parent := r.Parent
		if item := m.findWorkItem(r.Parent); item != nil {
			parent = detailReference(item.Title, item.ID)
		}
		relations = append(relations, detailFieldLine("Epic  ", parent, width, m.styles.Muted))
	}
	if r.Template != "" {
		relations = append(relations, detailFieldLine("Template  ", r.Template, width, m.styles.Muted))
	}
	if len(relations) > 0 {
		lines = append(lines, "", m.styles.Heading.Render("Relations"))
		lines = append(lines, relations...)
	}
	if len(r.Owners) > 0 {
		owners := make([]string, 0, len(r.Owners))
		for _, owner := range r.Owners {
			owners = append(owners, m.assigneeDisplayLabel(owner))
		}
		lines = append(lines, "", m.styles.Heading.Render("Owners"))
		lines = append(lines, detailChipLines(owners, width, func(value string) string {
			return m.styles.Chip.Render(value)
		})...)
	}
	if len(r.Assignees) > 0 {
		assignees := make([]string, 0, len(r.Assignees))
		for _, assignee := range r.Assignees {
			assignees = append(assignees, m.assigneeDisplayLabel(assignee))
		}
		lines = append(lines, "", m.styles.Heading.Render("Assignees"))
		lines = append(lines, detailChipLines(assignees, width, func(value string) string {
			return m.styles.Chip.Render(value)
		})...)
	}
	if len(r.Labels) > 0 {
		lines = append(lines, "", m.styles.Heading.Render("Labels"))
		lines = append(lines, detailChipLines(sortedUniqueLabels(r.Labels), width, func(value string) string {
			return m.renderLabel(value)
		})...)
	}
	if len(r.DependsOn) > 0 {
		dependencies := make([]string, 0, len(r.DependsOn))
		for _, dependencyID := range r.DependsOn {
			dependency := dependencyID
			if item := m.findWorkItem(dependencyID); item != nil {
				dependency = detailReference(item.Title, item.ID)
			}
			dependencies = append(dependencies, dependency)
		}
		lines = append(lines, "", m.styles.Heading.Render("Depends on"))
		lines = append(lines, detailChipLines(dependencies, width, func(value string) string {
			return m.styles.Chip.Render(value)
		})...)
	}
	if r.RemoteURL != "" {
		lines = append(lines, "", m.styles.Heading.Render("GitLab"), m.styles.Pull.Render(r.RemoteURL))
	} else if r.RemoteRef != "" {
		lines = append(lines, "", m.styles.Heading.Render("GitLab"), m.styles.Pull.Render(r.RemoteRef))
	}
	if r.Action != "" {
		lines = append(lines, "", m.styles.Heading.Render("Sync"), syncBadge(m.styles, r.Action))
		if len(r.Fields) > 0 {
			lines = append(lines, m.styles.Muted.Render("Changed: ")+strings.Join(r.Fields, ", "))
		}
	}
	if r.Path != "" {
		path := r.Path
		if abs, err := filepath.Abs(path); err == nil {
			path = osc8("file://"+abs, path)
		}
		lines = append(lines, "", m.styles.Muted.Render("File  ")+path)
	}
	if r.Description != "" {
		description := m.markdownRenderer.Render(r.ID, r.Description, max(20, width-2), m.theme.Name, m.markdownMode)
		lines = append(lines, "", m.styles.Heading.Render("Description"), description)
	}
	return cropLinesFrom(strings.Join(lines, "\n"), m.detailOffset, height)
}

func detailReference(title, id string) string {
	title = strings.TrimSpace(title)
	id = strings.TrimSpace(id)
	if title == "" || strings.EqualFold(title, id) {
		return id
	}
	if id == "" {
		return title
	}
	return fmt.Sprintf("%s (%s)", title, id)
}

func detailChipLines(values []string, width int, render func(string) string) []string {
	if len(values) == 0 {
		return nil
	}
	width = max(4, width)
	lines := make([]string, 0, len(values))
	current := ""
	for _, value := range values {
		value = truncate(value, max(1, width-4))
		chip := render(value)
		if current != "" && lipgloss.Width(current)+1+lipgloss.Width(chip) > width {
			lines = append(lines, current)
			current = chip
			continue
		}
		if current == "" {
			current = chip
		} else {
			current += " " + chip
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

func detailFieldLine(label, value string, width int, style lipgloss.Style) string {
	prefix := style.Render(label)
	available := max(1, width-lipgloss.Width(prefix))
	return prefix + truncate(value, available)
}

func formatDetailTime(value time.Time) string {
	return value.Local().Format("2006-01-02 15:04 MST")
}

func (m Model) assigneeDisplayLabel(value string) string {
	username := strings.TrimSpace(strings.TrimPrefix(value, "@"))
	if username == "" {
		return value
	}
	name := strings.TrimSpace(m.assigneeNames[strings.ToLower(username)])
	if name == "" || strings.EqualFold(name, username) {
		return "@" + username
	}
	return name
}

func (m Model) renderBlockedDetails(r row, width, height int) string {
	reason := strings.TrimSpace(r.BlockedReason)
	hint := strings.TrimSpace(r.BlockedHint)
	for _, c := range m.syncChanges {
		if c.ID == r.ID && c.BlockedReason != "" {
			reason = c.BlockedReason
			hint = c.BlockedHint
			break
		}
	}
	if r.CollectionAction == portfoliosync.CollectionBlocked {
		for _, c := range m.collectionChanges {
			if c.ID == r.ID && c.Reason != "" {
				reason = c.Reason
				hint = c.BlockedHint
				break
			}
		}
	}
	if reason == "" {
		reason = "The item cannot be synchronized yet."
	}
	lines := []string{
		m.styles.Conflict.Render("⚠ BLOCKED"),
		m.styles.Title.Render(r.Title),
		strings.Repeat("─", max(4, min(width, 44))),
		"",
		m.styles.Heading.Render("Reason"),
		reason,
	}
	if hint != "" {
		lines = append(lines, "", m.styles.Heading.Render("How to fix"), hint)
	}
	lines = append(lines, "", m.styles.Muted.Render("This item will be skipped; independent sync items can still be applied."))
	if r.CollectionAction == "" && strings.Contains(strings.ToLower(reason), "milestone") {
		lines = append(lines, "", m.hints(width, "m", "choose/remove milestone", "e", "edit fields"))
	}
	if r.CollectionAction == "" && (r.BlockedDependency == "parent" || r.BlockedDependency == "milestone") {
		lines = append(lines, "", m.hints(width, "r", "take GitLab + import dependency", "D", "detach relation"))
	}
	return cropLinesFrom(strings.Join(lines, "\n"), m.detailOffset, height)
}

func (m Model) renderConflictDetails(r row, width, height int) string {
	choice := "unresolved"
	if p := m.resolutions[r.ID]; p != "" {
		choice = string(p)
	}
	lines := []string{m.styles.Conflict.Render("! CONFLICT"), m.styles.Title.Render(r.Title), strings.Repeat("─", max(4, min(width, 44)))}
	if len(r.Diffs) > 0 {
		lines = append(lines, "", m.styles.Heading.Render(fmt.Sprintf("%d field difference(s)", len(r.Diffs))))
		shown := 0
		for _, d := range r.Diffs {
			if d.Field == "description" {
				continue
			}
			lines = append(lines, m.renderFieldDiff(d, width))
			shown++
			if shown >= 3 {
				break
			}
		}
		if containsFieldDiff(r.Diffs, "description") {
			lines = append(lines, m.styles.Muted.Render("Description also differs — press d or Enter for the full diff."))
		}
	} else if len(r.Fields) > 0 {
		lines = append(lines, "", m.styles.Heading.Render("Fields changed on both sides"), strings.Join(r.Fields, ", "))
	}
	lines = append(lines, "", "Resolution: "+m.styles.Conflict.Render(choice), m.hints(width, "l", "local wins", "r", "GitLab wins", "a", "apply item", "d", "full diff"))
	return cropLinesFrom(strings.Join(lines, "\n"), m.detailOffset, height)
}

func containsFieldDiff(diffs []portfoliosync.FieldDiff, field string) bool {
	for _, d := range diffs {
		if d.Field == field {
			return true
		}
	}
	return false
}

func (m Model) renderStatusBar(width int) string {
	message := strings.TrimSpace(m.status)
	prefix := "ℹ "
	style := m.styles.Status

	if m.err != nil {
		message = m.err.Error()
		if m.logger != nil && m.logger.Path() != "" {
			message += "  [log: " + m.logger.Path() + "]"
		}
		prefix = "✕ "
		style = m.styles.Error
	} else if m.busy && m.syncRun != nil {
		message = m.syncRunStatus()
		prefix = ""
	} else if m.busy && m.syncProgress != nil {
		message = syncProgressStatus(*m.syncProgress)
		prefix = ""
	} else if m.busy {
		prefix = "◌ "
	}

	if message == "" {
		message = "Ready"
		prefix = "✓ "
	}

	contentWidth := max(1, width-2)
	text := truncateANSI(prefix+message, contentWidth)
	pad := max(0, contentWidth-lipgloss.Width(text))

	// The status occupies its own full-width row and is intentionally separate
	// from keyboard hints. This makes transient information and errors visible
	// without visually merging them into the command menu.
	return style.Inline(true).Render(" " + text + strings.Repeat(" ", pad) + " ")
}

func (m Model) renderFooter(width int) string {
	var pairs [][2]string
	if m.syncConfirm != nil {
		pairs = [][2]string{{"enter", "confirm"}, {"esc", "cancel"}}
	} else if m.projectImport != nil {
		pairs = [][2]string{{"j/k", "navigate"}, {"/", "search"}, {"enter", "import/refresh"}, {"esc", "cancel"}}
	} else if m.workItemImport != nil {
		if m.workItemImport.Kind == domain.KindEpic {
			pairs = [][2]string{{"j/k", "navigate"}, {"/", "search"}, {"enter", "import/refresh"}, {"c", "children"}, {"esc", "cancel"}}
		} else {
			pairs = [][2]string{
				{"j/k", "navigate"},
				{"space", "select"},
				{"a", "all visible"},
				{"/", "search"},
				{"enter", "import selected"},
				{"esc", "cancel"},
			}
		}
	} else if m.createForm != nil {
		action := "create"
		if m.createForm.Import {
			action = "import"
		} else if m.createForm.Editing {
			action = "save"
		}
		if m.createForm.Picker != nil {
			pairs = [][2]string{{"type", "filter"}, {"↑/↓", "navigate"}, {"enter", "select"}, {"esc", "cancel picker"}}
		} else {
			pairs = [][2]string{{"tab", "field"}, {"shift+tab", "previous"}, {"enter", "choose/next"}, {"ctrl+s", action}, {"ctrl+g", "writing assistant"}, {"E", "external description"}, {"esc", "cancel"}}
		}
	} else if m.justCreated != nil {
		pairs = [][2]string{{"e", "edit description"}, {"enter", "select"}, {"esc", "close"}}
	} else if m.detailView {
		pairs = [][2]string{{"esc", "list"}, {"e", "edit fields"}, {"E", "description"}, {"ctrl+d/u", "scroll"}, {"o", "open web"}}
	} else if m.page == PageSync && m.diffView {
		pairs = [][2]string{{"esc", "back"}, {"l", "local"}, {"r", "GitLab"}, {"space", "select"}, {"a", "apply selection"}, {"ctrl+d/u", "scroll"}}
	} else if m.page == PageSync {
		pairs = [][2]string{{"j/k", "navigate"}, {"space", "select"}, {"a", "apply selection"}, {"S", "apply ready"}, {"enter/d", "diff"}, {"l/r", "force source"}, {"D", "detach blocked"}, {"A", "visible"}, {"x", "clear"}, {"o", "open web"}}
	} else if m.page == PageBoard {
		pairs = [][2]string{{"h/l", "column"}, {"j/k", "item"}, {"H/L", "move"}, {"enter", "details"}, {"tab", "issues/epics"}, {"n", "new"}, {"e", "edit"}, {"/", "search"}, {"f", "filters"}, {"o", "open web"}}
	} else if m.page == PageProjects || m.page == PageMilestones {
		pairs = [][2]string{{"j/k", "navigate"}, {"enter", "details"}, {"n", "new"}, {"i", "browse import"}, {"u", "refresh issues"}, {"e", "edit"}, {"/", "search"}, {"f", "filters"}, {"s", "plan"}, {"h/l", "fold"}, {"o", "open web"}}
	} else if m.page == PageEpics {
		pairs = [][2]string{{"j/k", "navigate"}, {"enter", "details"}, {"n", "new"}, {"i", "browse import"}, {"v", "issues"}, {"e", "edit"}, {"E", "description"}, {"/", "search"}, {"f", "filters"}, {"u", "refresh descendants"}, {"s", "plan"}, {"h/l", "fold"}, {"o", "open web"}}
	} else {
		pairs = [][2]string{{"j/k", "navigate"}, {"enter", "details"}, {"n", "new"}, {"i", "browse import"}, {"e", "edit"}, {"E", "description"}, {"/", "search"}, {"f", "filters"}, {"s", "plan"}, {"I", "direct import"}, {"h/l", "fold"}, {"o", "open web"}}
	}

	if m.syncRun != nil && m.syncRun.Hidden && !m.syncRun.done() {
		pairs = append([][2]string{{"p", "show progress"}}, pairs...)
	}
	hints := make([]keyHint, 0, len(pairs))
	for _, p := range pairs {
		hints = append(hints, keyHint{Key: p[0], Desc: p[1]})
	}
	// "?" is taken as text in forms, pickers and import searches; F1 works
	// everywhere.
	pinned := helpHint
	if m.createForm != nil || m.filterPanel != nil || m.projectImport != nil || m.workItemImport != nil || m.milestoneImport != nil {
		pinned = keyHint{Key: "f1", Desc: "help"}
	}
	return " " + m.renderKeyHints(hints, &pinned, max(0, width-2))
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

func (m Model) syncRows() []row {
	if len(m.syncChanges) == 0 && len(m.collectionChanges) == 0 {
		return nil
	}
	changes := append([]portfoliosync.Change(nil), m.syncChanges...)
	var out []row
	for _, c := range changes {
		if c.Action == portfoliosync.ActionNoop {
			continue
		}
		r := row{ID: c.ID, Kind: c.Kind, Title: c.Title, Action: c.Action, Fields: c.Fields, Diffs: c.Diffs, Local: c.Local, RemoteState: c.RemoteState, BlockedReason: c.BlockedReason, BlockedHint: c.BlockedHint, BlockedDependency: c.BlockedDependency, BlockedReference: c.BlockedReference}
		if item := m.findWorkItem(c.ID); item != nil {
			base := m.workItemRow(item, 0, false, false)
			r.Path, r.Description, r.State, r.Status, r.Weight = base.Path, base.Description, base.State, base.Status, base.Weight
			r.Project, r.Parent, r.Milestone, r.Template = base.Project, base.Parent, base.Milestone, base.Template
			r.Labels, r.Assignees, r.DependsOn = base.Labels, base.Assignees, base.DependsOn
			r.CreatedAt, r.UpdatedAt = base.CreatedAt, base.UpdatedAt
			r.RemoteRef, r.RemoteURL = base.RemoteRef, base.RemoteURL
		} else if milestone := m.findMilestone(c.ID); milestone != nil {
			base := milestoneRow(milestone, 0, false, false, m.remote)
			r.Path, r.Description, r.State, r.RemoteRef, r.RemoteURL = base.Path, base.Description, base.State, base.RemoteRef, base.RemoteURL
		}
		out = append(out, r)
	}
	for _, c := range m.collectionChanges {
		title := c.Member.Title
		if strings.TrimSpace(c.CollectionTitle) != "" {
			title = fmt.Sprintf("%s · %s", c.CollectionTitle, c.Member.Title)
		}
		action := portfoliosync.ActionPull
		if c.Action == portfoliosync.CollectionBlocked {
			action = portfoliosync.ActionBlocked
		}
		remoteRef := "#" + c.Member.IID
		if c.Member.Kind == domain.KindEpic {
			remoteRef = "&" + c.Member.IID
		}
		out = append(out, row{ID: c.ID, Kind: c.Member.Kind, Title: title, Action: action, Fields: []string{"collection", string(c.CollectionKind), string(c.Action)}, Project: c.Member.ProjectPath, Parent: c.Member.ParentID, RemoteRef: remoteRef, Description: c.Reason, BlockedReason: c.Reason, BlockedHint: c.BlockedHint, Synthetic: true, CollectionAction: c.Action, CollectionKind: c.CollectionKind, CollectionID: c.CollectionID})
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := syncRank(out[i].Action), syncRank(out[j].Action)
		if ri != rj {
			return ri < rj
		}
		return rowUpdatedBefore(out[i], out[j])
	})
	return out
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

func (m Model) loadCmd() tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		items := markdown.New(cfg)
		epics, err := items.List(domain.KindEpic)
		if err != nil {
			return loadedMsg{err: err}
		}
		issues, err := items.List(domain.KindIssue)
		if err != nil {
			return loadedMsg{err: err}
		}
		projects, err := markdown.NewProjectRepository(cfg).List()
		if err != nil {
			return loadedMsg{err: err}
		}
		milestones, err := markdown.NewMilestoneRepository(cfg).List()
		return loadedMsg{epics: epics, issues: issues, projects: projects, milestones: milestones, err: err}
	}
}

func (m Model) syncPlanCmd(generation uint64, full bool) tea.Cmd {
	cfg, remote, store := m.cfg, m.remote, m.store
	items := append(append([]*domain.WorkItem{}, m.epics...), m.issues...)
	projects := append([]*domain.Project{}, m.projects...)
	milestones := append([]*domain.Milestone{}, m.milestones...)
	debug := m.debug
	debugOut := io.Discard
	if m.logger != nil {
		debugOut = m.logger.Writer()
	}
	return func() tea.Msg {
		ctx := context.Background()
		plan, err := portfoliosync.RemotePlanWithOptions(ctx, cfg, remote, items, store, debug, debugOut, portfoliosync.RemotePlanOptions{Full: full})
		if err != nil {
			return syncPlanMsg{generation: generation, err: err}
		}
		mchanges, err := portfoliosync.RemoteMilestonePlanWithOptions(ctx, cfg, remote, milestones, store, debug, debugOut, plan.FullVerification)
		if err != nil {
			return syncPlanMsg{generation: generation, err: err}
		}
		var collectionPlan portfoliosync.CollectionPlan
		if plan.FullVerification {
			collectionPlan, err = portfoliosync.RemoteCollectionPlan(ctx, cfg, remote, items, projects, milestones, store)
			if err != nil {
				return syncPlanMsg{generation: generation, err: err}
			}
			if err := store.MarkRemoteFullScan(remote, plan.ScanStartedAt); err != nil {
				return syncPlanMsg{generation: generation, err: err}
			}
		}
		changes := append(mchanges, plan.Changes...)
		return syncPlanMsg{changes: changes, collections: collectionPlan.Changes, generation: generation, full: plan.FullVerification, candidates: plan.RemoteCandidates}
	}
}

func (m Model) syncApplyBatchCmd(request syncBatchRequest, progress chan<- portfoliosync.ProgressEvent) tea.Cmd {
	cfg, remote, store := m.cfg, m.remote, m.store
	itemsRepo, projectRepo, milestoneRepo := m.itemsRepo, m.projectRepo, m.milestoneRepo
	items := append(append([]*domain.WorkItem{}, m.epics...), m.issues...)
	projects := append([]*domain.Project{}, m.projects...)
	milestones := append([]*domain.Milestone{}, m.milestones...)
	overrides := make(map[string]portfoliosync.ConflictPolicy, len(m.resolutions))
	for id, p := range m.resolutions {
		overrides[id] = p
	}
	sourceOverrides := make(map[string]portfoliosync.SyncSource, len(m.sourceOverrides))
	for id, source := range m.sourceOverrides {
		sourceOverrides[id] = source
	}
	dependencyResolutions := make(map[string]portfoliosync.DependencyResolution, len(m.dependencyResolutions))
	for id, resolution := range m.dependencyResolutions {
		dependencyResolutions[id] = resolution
	}
	debug := m.debug
	debugOut := io.Discard
	if m.logger != nil {
		debugOut = m.logger.Writer()
	}
	return func() tea.Msg {
		defer close(progress)
		ctx := context.Background()
		result := portfoliosync.ApplyResult{}
		itemIDs := append([]string{}, request.ItemIDs...)
		var collectionPlan portfoliosync.CollectionPlan
		var collectionResult portfolioimport.CollectionApplyResult
		if request.IncludeCollections {
			var err error
			progress <- portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressCollections, Message: "Discovering tracked collections", Indeterminate: true}
			collectionPlan, err = portfoliosync.RemoteCollectionPlan(ctx, cfg, remote, items, projects, milestones, store)
			if err != nil {
				return syncApplyMsg{request: request, err: fmt.Errorf("collection plan: %w", err)}
			}
			collectionResult, err = portfolioimport.ApplyCollectionImports(ctx, cfg, remote, itemsRepo, projectRepo, milestoneRepo, collectionPlan, nil)
			if err != nil {
				return syncApplyMsg{request: request, err: err}
			}
			imported := collectionResult.ImportedMembers
			progress <- portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressCollections, Current: imported, Total: imported, Message: fmt.Sprintf("%d imported", imported)}
			epics, err := itemsRepo.List(domain.KindEpic)
			if err != nil {
				return syncApplyMsg{request: request, err: err}
			}
			issues, err := itemsRepo.List(domain.KindIssue)
			if err != nil {
				return syncApplyMsg{request: request, err: err}
			}
			items = append(epics, issues...)
			seen := make(map[string]bool, len(itemIDs)+len(collectionResult.LocalIDs))
			uniqueIDs := make([]string, 0, len(itemIDs)+len(collectionResult.LocalIDs))
			for _, id := range append(itemIDs, collectionResult.LocalIDs...) {
				appendUnique(&uniqueIDs, seen, id)
			}
			itemIDs = uniqueIDs
		}
		forceGitLabIDs := []string{}
		for _, id := range itemIDs {
			if sourceOverrides[id] == portfoliosync.SourceGitLab {
				forceGitLabIDs = append(forceGitLabIDs, id)
			}
		}
		if len(forceGitLabIDs) > 0 {
			if _, err := portfolioimport.RefreshMappedWorkItems(ctx, cfg, remote, itemsRepo, projectRepo, milestoneRepo, forceGitLabIDs); err != nil {
				return syncApplyMsg{request: request, err: fmt.Errorf("prepare forced GitLab source: %w", err)}
			}
			epics, err := itemsRepo.List(domain.KindEpic)
			if err != nil {
				return syncApplyMsg{request: request, err: err}
			}
			issues, err := itemsRepo.List(domain.KindIssue)
			if err != nil {
				return syncApplyMsg{request: request, err: err}
			}
			items = append(epics, issues...)
		}
		if len(itemIDs) > 0 {
			var err error
			result, err = portfoliosync.NewApplier(cfg, itemsRepo, projectRepo, store).Apply(ctx, remote, items, portfoliosync.ApplyOptions{
				ConflictPolicy:        portfoliosync.ConflictFail,
				ConflictOverrides:     overrides,
				SourceOverrides:       sourceOverrides,
				DependencyResolutions: dependencyResolutions,
				ItemIDs:               itemIDs,
				DebugGraphQL:          debug,
				DebugOut:              debugOut,
				Progress: func(event portfoliosync.ProgressEvent) {
					progress <- event
				},
			})
			if err != nil {
				return syncApplyMsg{result: result, request: request, err: err}
			}
		}
		if request.IncludeCollections {
			result.ImportedMembers = collectionResult.ImportedMembers
			result.MissingRemoteMembers = collectionResult.MissingRemoteMembers
			if err := store.RecordCollectionPlan(remote, collectionPlan); err != nil {
				return syncApplyMsg{result: result, request: request, err: fmt.Errorf("record collection baselines: %w", err)}
			}
		}
		return syncApplyMsg{result: result, request: request}
	}
}

func (m Model) collectionRefreshCmd(kind portfoliosync.CollectionKind, localID string) tea.Cmd {
	cfg, remote, store := m.cfg, m.remote, m.store
	itemsRepo, projectRepo, milestoneRepo := m.itemsRepo, m.projectRepo, m.milestoneRepo
	items := append(append([]*domain.WorkItem{}, m.epics...), m.issues...)
	projects := append([]*domain.Project{}, m.projects...)
	milestones := append([]*domain.Milestone{}, m.milestones...)
	debug := m.debug
	debugOut := io.Discard
	if m.logger != nil {
		debugOut = m.logger.Writer()
	}
	return func() tea.Msg {
		ctx := context.Background()
		plan, err := portfoliosync.RemoteCollectionPlanFor(ctx, cfg, remote, kind, localID, items, projects, milestones, store, nil)
		if err != nil {
			return collectionRefreshedMsg{kind: kind, id: localID, err: err}
		}
		collectionResult, err := portfolioimport.ApplyCollectionImports(ctx, cfg, remote, itemsRepo, projectRepo, milestoneRepo, plan, nil)
		if err != nil {
			return collectionRefreshedMsg{kind: kind, id: localID, err: err}
		}
		epics, err := itemsRepo.List(domain.KindEpic)
		if err != nil {
			return collectionRefreshedMsg{kind: kind, id: localID, err: err}
		}
		issues, err := itemsRepo.List(domain.KindIssue)
		if err != nil {
			return collectionRefreshedMsg{kind: kind, id: localID, err: err}
		}
		items = append(epics, issues...)
		selected := map[string]bool{}
		for _, id := range collectionResult.LocalIDs {
			if strings.TrimSpace(id) != "" {
				selected[id] = true
			}
		}
		if current, ok := plan.Current[portfoliosync.CollectionKey(kind, localID)]; ok {
			for _, member := range current.Members {
				if strings.TrimSpace(member.LocalID) != "" {
					selected[member.LocalID] = true
				}
			}
		}
		ids := make([]string, 0, len(selected))
		for id := range selected {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		result := portfoliosync.ApplyResult{}
		if len(ids) > 0 {
			result, err = portfoliosync.NewApplier(cfg, itemsRepo, projectRepo, store).Apply(ctx, remote, items, portfoliosync.ApplyOptions{ConflictPolicy: portfoliosync.ConflictFail, ItemIDs: ids, DebugGraphQL: debug, DebugOut: debugOut})
			if err != nil {
				return collectionRefreshedMsg{kind: kind, id: localID, result: result, err: err}
			}
		}
		result.ImportedMembers, result.MissingRemoteMembers = collectionResult.ImportedMembers, collectionResult.MissingRemoteMembers
		if err := store.RecordCollectionPlan(remote, plan); err != nil {
			return collectionRefreshedMsg{kind: kind, id: localID, result: result, err: err}
		}
		return collectionRefreshedMsg{kind: kind, id: localID, result: result}
	}
}

func editorCmd(path string) tea.Cmd {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		return func() tea.Msg {
			return editorFinishedMsg{err: fmt.Errorf("no editor configured: set VISUAL or EDITOR")}
		}
	}
	cmd := exec.Command("sh", "-c", editor+` "$1"`, "portfolio-editor", path)
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorFinishedMsg{err: err} })
}

func (m *Model) openSelectedInBrowser() tea.Cmd {
	r, ok := m.selected()
	if !ok || r.Synthetic {
		m.status = "Select an item with a web page first"
		return nil
	}
	url := strings.TrimSpace(r.RemoteURL)
	if url == "" {
		m.status = "Selected item has no web page"
		return nil
	}
	m.status = "Opening web page…"
	return openBrowserCmd(url)
}

func openBrowserCmd(url string) tea.Cmd {
	return func() tea.Msg {
		var command *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			command = exec.Command("open", url)
		case "windows":
			command = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		default:
			command = exec.Command("xdg-open", url)
		}
		if err := command.Start(); err != nil {
			return browserOpenedMsg{url: url, err: err}
		}
		_ = command.Process.Release()
		return browserOpenedMsg{url: url}
	}
}

func selectRemote(cfg config.Config, requested string) (string, error) {
	if requested != "" {
		if _, ok := cfg.Remotes[requested]; !ok {
			return "", fmt.Errorf("remote %q is not configured", requested)
		}
		return requested, nil
	}
	if len(cfg.Remotes) == 0 {
		return "", nil
	}
	if len(cfg.Remotes) > 1 {
		return "", fmt.Errorf("multiple remotes configured; select one with --remote")
	}
	for name := range cfg.Remotes {
		return name, nil
	}
	return "", nil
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

func (m Model) gitLabBaseURL(remoteName string) string {
	remoteName = strings.TrimSpace(remoteName)
	if remoteName == "" {
		remoteName = m.remote
	}
	rcfg, ok := m.cfg.Remotes[remoteName]
	if !ok {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(rcfg.URL), "/")
}

func (m Model) gitLabProjectURL(project *domain.Project) string {
	if project == nil || strings.TrimSpace(project.GitLab.Path) == "" {
		return ""
	}
	remoteName := project.GitLab.Remote
	if strings.TrimSpace(remoteName) == "" {
		remoteName = m.remote
	}
	base := m.gitLabBaseURL(remoteName)
	if base == "" {
		return ""
	}
	return base + "/" + strings.TrimLeft(strings.TrimSpace(project.GitLab.Path), "/")
}

func (m Model) gitLabWorkItemURL(item *domain.WorkItem, ref domain.RemoteRef) string {
	// Prefer an absolute web URL persisted from GitLab when one is available.
	if u := strings.TrimSpace(ref.URL); strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}

	iid := strings.TrimSpace(ref.IID)
	if iid == "" {
		iid = remoteIIDFromReference(ref.Reference)
	}
	if iid == "" {
		return ""
	}

	switch item.Kind {
	case domain.KindIssue:
		project := m.findProject(item.Project)
		projectURL := m.gitLabProjectURL(project)
		if projectURL == "" {
			return ""
		}
		return projectURL + "/-/issues/" + iid

	case domain.KindEpic:
		rcfg, ok := m.cfg.Remotes[m.remote]
		if !ok || strings.TrimSpace(rcfg.GroupPath) == "" {
			return ""
		}
		base := m.gitLabBaseURL(m.remote)
		if base == "" {
			return ""
		}
		return base + "/groups/" + strings.Trim(strings.TrimSpace(rcfg.GroupPath), "/") + "/-/epics/" + iid
	}

	return ""
}

func remoteIIDFromReference(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	// Supports common stored references such as "#123", "&42", "!7" and "123".
	ref = strings.TrimLeft(ref, "#&!")
	for i, r := range ref {
		if r < '0' || r > '9' {
			return ref[:i]
		}
	}
	return ref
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

func countNonNoop(changes []portfoliosync.Change) int {
	n := 0
	for _, c := range changes {
		if c.Action != portfoliosync.ActionNoop {
			n++
		}
	}
	return n
}

func syncRank(a portfoliosync.Action) int {
	switch a {
	case portfoliosync.ActionBlocked:
		return 0
	case portfoliosync.ActionConflict:
		return 1
	case portfoliosync.ActionPull:
		return 1
	case portfoliosync.ActionCreate:
		return 2
	case portfoliosync.ActionUpdate, portfoliosync.ActionClose:
		return 3
	default:
		return 4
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

func syncBadge(s Styles, a portfoliosync.Action) string {
	switch a {
	case portfoliosync.ActionConflict:
		return s.Conflict.Render("! CONFLICT")
	case portfoliosync.ActionBlocked:
		return s.Conflict.Render("⚠ BLOCKED")
	case portfoliosync.ActionPull:
		return s.Pull.Render("↓ PULL")
	case portfoliosync.ActionCreate:
		return s.Push.Render("↑ CREATE")
	case portfoliosync.ActionUpdate:
		return s.Push.Render("↑ UPDATE")
	case portfoliosync.ActionClose:
		return s.Push.Render("↑ CLOSE")
	default:
		return s.Muted.Render("= SYNCED")
	}
}

func osc8(url, text string) string {
	if strings.TrimSpace(url) == "" {
		return text
	}
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

func wrapPlain(s string, width int) string {
	if width < 10 {
		return s
	}
	var out []string
	for _, paragraph := range strings.Split(s, "\n") {
		if len(paragraph) <= width {
			out = append(out, paragraph)
			continue
		}
		words := strings.Fields(paragraph)
		line := ""
		for _, word := range words {
			if line == "" {
				line = word
			} else if lipgloss.Width(line)+1+lipgloss.Width(word) <= width {
				line += " " + word
			} else {
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func cropLinesFrom(s string, offset, height int) string {
	lines := strings.Split(s, "\n")
	if offset >= len(lines) {
		offset = max(0, len(lines)-1)
	}
	end := min(len(lines), offset+height)
	visible := append([]string(nil), lines[offset:end]...)
	if end < len(lines) && len(visible) > 0 {
		visible[len(visible)-1] = "…"
	}
	return strings.Join(visible, "\n")
}

func truncate(s string, width int) string {
	if width <= 0 || lipgloss.Width(s) <= width {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && lipgloss.Width(string(runes))+1 > width {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

func truncateANSI(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	return ansi.Truncate(s, width, "…")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// synthesizeSelectedEpic opens the edit form with the LLM synthesis assistant.
func (m Model) synthesizeSelectedEpic() (tea.Model, tea.Cmd) {
	r, ok := m.selected()
	if !ok || r.Synthetic || r.Kind != domain.KindEpic {
		m.err = fmt.Errorf("select an epic to synthesize")
		m.status = "Epic synthesis unavailable"
		return m, nil
	}
	if m.busy {
		m.status = "Wait for the current operation to finish"
		return m, nil
	}
	if !m.llmStatus.Available {
		m.err = fmt.Errorf("LLM assistant unavailable: check the LLM provider configuration")
		m.status = "Epic synthesis unavailable"
		return m, nil
	}
	item, err := m.itemsRepo.Find(domain.KindEpic, r.ID)
	if err != nil {
		m.err = err
		m.status = "Cannot load epic"
		return m, nil
	}
	if strings.TrimSpace(item.Description) != "" {
		m.err = fmt.Errorf("epic %q already has a description; synthesis only fills empty descriptions", item.Title)
		m.status = "Epic synthesis skipped"
		return m, nil
	}
	_, count, _ := m.epicEvidence(r.ID)
	if count == 0 {
		m.err = fmt.Errorf("epic %q has no linked local issues; import or attach issues before synthesis", item.Title)
		m.status = "Epic synthesis unavailable"
		return m, nil
	}
	form, err := m.newContextualEditForm()
	if err != nil {
		m.err = err
		m.status = "Cannot edit epic"
		return m, nil
	}
	m.createForm = form
	_ = prepareCreateForm(form)
	next, cmd := m.startEpicSynthesis()
	updated := next.(Model)
	if updated.createForm != nil && updated.createForm.Assistant == nil {
		updated.createForm = nil
		updated.err = fmt.Errorf("epic synthesis could not start: %s", updated.status)
		updated.status = "Epic synthesis unavailable"
	}
	return updated, cmd
}

package server

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/adejoux/portfolio-cli/internal/authoring"
	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/llm"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	portfoliosearch "github.com/adejoux/portfolio-cli/internal/search"
	"github.com/adejoux/portfolio-cli/internal/service"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/portfolio-cli/internal/template"
	"github.com/adejoux/portfolio-cli/internal/usercache"
)

//go:embed static/*
var embeddedStatic embed.FS

type Options struct {
	Listen       string
	Remote       string
	NoUI         bool
	Open         bool
	Debug        bool
	TokenEnv     string
	PollInterval time.Duration
	Logger       *log.Logger
}

type Server struct {
	cfg        config.Config
	opts       Options
	readModel  *service.ReadModel
	service    *service.Service
	items      *markdown.Repository
	projects   *markdown.ProjectRepository
	milestones *markdown.MilestoneRepository
	syncStore  *portfoliosync.Store
	userCache  *usercache.Store
	authoring  *authoring.Service
	llmStatus  llm.Status
	// llm writes release notes; nil when llmStatus is unavailable.
	llm llm.Generator

	events     *eventBroker
	operations *operationManager
	watcher    *portfolioWatcher

	mutationMu sync.Mutex
	token      string

	// Background operations (imports, sync apply) run under bgCtx so that
	// shutting the server down cancels in-flight GitLab calls, and Run waits
	// for them before returning instead of exiting mid-write.
	bgCtx          context.Context
	stopBackground context.CancelFunc
	background     sync.WaitGroup

	instanceID string
	handler    http.Handler
}

func New(cfg config.Config, opts Options) (*Server, error) {
	if strings.TrimSpace(opts.Listen) == "" {
		opts.Listen = "127.0.0.1:8080"
	}
	remote, err := resolveRemote(cfg, opts.Remote)
	if err != nil {
		return nil, err
	}
	opts.Remote = remote

	token := ""
	if strings.TrimSpace(opts.TokenEnv) != "" {
		token = strings.TrimSpace(os.Getenv(opts.TokenEnv))
		if token == "" {
			return nil, fmt.Errorf("environment variable %s is empty", opts.TokenEnv)
		}
	}
	if !isLoopbackListen(opts.Listen) && token == "" {
		return nil, fmt.Errorf(
			"refusing to listen on %q without authentication; use --token-env or bind to 127.0.0.1",
			opts.Listen,
		)
	}
	if opts.Logger == nil {
		opts.Logger = log.New(os.Stderr, "portfolio-server ", log.LstdFlags)
	}

	items := markdown.New(cfg)
	projects := markdown.NewProjectRepository(cfg)
	milestones := markdown.NewMilestoneRepository(cfg)
	events := newEventBroker()
	llmClient, llmStatus := llm.New(cfg.LLM)

	bgCtx, stopBackground := context.WithCancel(context.Background())
	s := &Server{
		bgCtx:          bgCtx,
		stopBackground: stopBackground,
		cfg:            cfg,
		opts:           opts,
		readModel:      service.NewReadModel(cfg, remote),
		service:        service.New(items, projects, template.New(cfg), milestones),
		items:          items,
		projects:       projects,
		milestones:     milestones,
		syncStore:      portfoliosync.NewStore(cfg.Storage.Root),
		userCache:      usercache.NewStore(cfg.Storage.Root),
		authoring:      authoring.New(cfg, llmClient),
		llmStatus:      llmStatus,
		llm:            llm.AsGenerator(llmClient),
		events:         events,
		operations:     newOperationManager(events),
		watcher:        newPortfolioWatcher(cfg),
		token:          token,
		instanceID:     fmt.Sprintf("srv_%x", time.Now().UTC().UnixNano()),
	}
	s.handler = s.routes()
	return s, nil
}

func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) Run(ctx context.Context) error {
	initial, err := s.readModel.Load(ctx)
	if err != nil {
		return err
	}

	refreshCtx, cancelRefresh := context.WithTimeout(ctx, 5*time.Second)
	refreshed, refreshErr := s.refreshAssigneeNames(refreshCtx, initial)
	cancelRefresh()
	if refreshErr != nil {
		s.opts.Logger.Printf("assignee name refresh skipped: %v", refreshErr)
	} else if refreshed {
		if updated, reloadErr := s.readModel.Load(ctx); reloadErr != nil {
			s.opts.Logger.Printf("assignee cache loaded but read model refresh failed: %v", reloadErr)
		} else {
			initial = updated
		}
	}

	httpServer := &http.Server{
		Addr:              s.opts.Listen,
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	listener, err := net.Listen("tcp", s.opts.Listen)
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.opts.Listen, err)
	}
	defer listener.Close()

	s.opts.Logger.Printf(
		"listening on http://%s (revision=%d, epics=%d, issues=%d, projects=%d)",
		listener.Addr().String(), initial.Revision, len(initial.Epics), len(initial.Issues), len(initial.Projects),
	)

	watchCtx, cancelWatch := context.WithCancel(ctx)
	defer cancelWatch()
	go s.watcher.run(
		watchCtx, s.readModel, s.events, s.opts.PollInterval,
		func(err error) { s.opts.Logger.Printf("reload error: %v", err) },
	)

	if s.opts.Open && !s.opts.NoUI {
		go func() {
			// Give the listener a brief head start before handing the URL to
			// the desktop browser.
			time.Sleep(100 * time.Millisecond)
			if err := openBrowser("http://" + browserAddress(listener.Addr())); err != nil {
				s.opts.Logger.Printf("open browser: %v", err)
			}
		}()
	}

	errCh := make(chan error, 1)
	go func() {
		err := httpServer.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errCh <- err
	}()

	defer s.stopBackgroundOperations()

	select {
	case <-ctx.Done():
		cancelWatch()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return <-errCh
	case err := <-errCh:
		return err
	}
}

// goBackground runs an asynchronous operation that Run waits for on shutdown.
func (s *Server) goBackground(run func()) {
	s.background.Add(1)
	go func() {
		defer s.background.Done()
		run()
	}()
}

// stopBackgroundOperations cancels running imports and sync applies, then
// waits a bounded time for them to stop so their last local write completes.
func (s *Server) stopBackgroundOperations() {
	s.stopBackground()
	done := make(chan struct{})
	go func() {
		s.background.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		s.opts.Logger.Printf("background operations still running after shutdown timeout")
	}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/portfolio", s.handlePortfolio)
	mux.HandleFunc("GET /api/v1/graph", s.handleGraph)
	mux.HandleFunc("GET /api/v1/visualizations", s.handleVisualizations)
	mux.HandleFunc("GET /api/v1/projects", s.handleProjects)
	mux.HandleFunc("GET /api/v1/projects/{id}", s.handleProject)
	mux.HandleFunc("GET /api/v1/epics", s.handleEpics)
	mux.HandleFunc("GET /api/v1/epics/{id}", s.handleEpic)
	mux.HandleFunc("GET /api/v1/issues", s.handleIssues)
	mux.HandleFunc("GET /api/v1/issues/{id}", s.handleIssue)
	mux.HandleFunc("GET /api/v1/milestones", s.handleMilestones)
	mux.HandleFunc("GET /api/v1/milestones-view", s.handleMilestonesView)
	mux.HandleFunc("GET /api/v1/milestones/{id}", s.handleMilestone)
	mux.HandleFunc("GET /api/v1/milestones/{id}/view", s.handleMilestoneView)
	mux.HandleFunc("GET /api/v1/search", s.handleSearch)
	mux.HandleFunc("GET /api/v1/events", s.handleEvents)
	mux.HandleFunc("GET /api/v1/operations", s.handleOperations)
	mux.HandleFunc("GET /api/v1/operations/{id}", s.handleOperation)
	mux.HandleFunc("GET /api/v1/remotes", s.handleRemotes)
	mux.HandleFunc("GET /api/v1/completions", s.handleCompletions)
	mux.HandleFunc("GET /api/v1/llm/status", s.handleLLMStatus)
	mux.HandleFunc("POST /api/v1/llm/draft", s.handleLLMDraft)
	mux.HandleFunc("GET /api/v1/llm/context", s.handleLLMContext)

	mux.HandleFunc("POST /api/v1/issues", s.handleCreateIssue)
	mux.HandleFunc("PATCH /api/v1/issues/{id}", s.handlePatchIssue)
	mux.HandleFunc("DELETE /api/v1/issues/{id}", s.handleDeleteIssue)
	mux.HandleFunc("DELETE /api/v1/epics/{id}", s.handleDeleteEpic)
	mux.HandleFunc("POST /api/v1/epics", s.handleCreateEpic)
	mux.HandleFunc("PATCH /api/v1/epics/{id}", s.handlePatchEpic)
	mux.HandleFunc("POST /api/v1/projects", s.handleCreateProject)
	mux.HandleFunc("PATCH /api/v1/projects/{id}", s.handlePatchProject)
	mux.HandleFunc("DELETE /api/v1/projects/{id}", s.handleDeleteProject)
	mux.HandleFunc("POST /api/v1/milestones", s.handleCreateMilestone)
	mux.HandleFunc("PATCH /api/v1/milestones/{id}", s.handlePatchMilestone)
	mux.HandleFunc("DELETE /api/v1/milestones/{id}", s.handleDeleteMilestone)
	mux.HandleFunc("GET /api/v1/milestones/{id}/release-notes", s.handleGetReleaseNotes)
	mux.HandleFunc("POST /api/v1/milestones/{id}/release-notes", s.handleWriteReleaseNotes)
	mux.HandleFunc("POST /api/v1/milestones/{id}/release-notes/publish", s.handlePublishReleaseNotes)

	mux.HandleFunc("POST /api/v1/sync/plan", s.handleSyncPlan)
	mux.HandleFunc("POST /api/v1/sync/apply", s.handleSyncApply)

	mux.HandleFunc("GET /api/v1/remotes/{remote}/issues", s.handleRemoteIssues)
	mux.HandleFunc("GET /api/v1/remotes/{remote}/epics", s.handleRemoteEpics)
	mux.HandleFunc("GET /api/v1/remotes/{remote}/projects", s.handleRemoteProjects)
	mux.HandleFunc("GET /api/v1/remotes/{remote}/milestones", s.handleRemoteMilestones)
	mux.HandleFunc("GET /api/v1/remotes/{remote}/statuses", s.handleRemoteStatuses)
	mux.HandleFunc("POST /api/v1/import/issues", s.handleImportIssues)
	mux.HandleFunc("POST /api/v1/import/epics", s.handleImportEpics)
	mux.HandleFunc("POST /api/v1/import/projects", s.handleImportProjects)
	mux.HandleFunc("POST /api/v1/import/milestones", s.handleImportMilestones)

	mux.HandleFunc("GET /openapi.json", s.handleOpenAPI)

	if !s.opts.NoUI {
		staticFS, _ := fs.Sub(embeddedStatic, "static")
		fileServer := http.FileServer(http.FS(staticFS))
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusNotFound, map[string]any{
					"type":     "about:blank",
					"title":    http.StatusText(http.StatusNotFound),
					"status":   http.StatusNotFound,
					"detail":   "API route not found",
					"method":   r.Method,
					"path":     r.URL.Path,
					"serverId": s.instanceID,
				})
				return
			}
			path := strings.TrimPrefix(r.URL.Path, "/")
			if path == "" {
				path = "index.html"
			}
			if path == "index.html" || path == "app.js" || path == "app.css" {
				w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
				w.Header().Set("Pragma", "no-cache")
			}
			if _, err := fs.Stat(staticFS, path); err != nil {
				// Never serve the SPA entry point for a missing static asset. A
				// cached index may refer to the previous hashed bundle during a
				// rolling update; returning HTML with 200 here produces a
				// misleading module-script MIME error in the browser.
				if strings.HasPrefix(path, "assets/") || path == "app.js" || path == "app.css" {
					w.Header().Set("Cache-Control", "no-store")
					w.Header().Set("X-Content-Type-Options", "nosniff")
					http.NotFound(w, r)
					return
				}
				// SPA fallback.
				w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
				w.Header().Set("Pragma", "no-cache")
				r2 := r.Clone(r.Context())
				u := *r.URL
				u.Path = "/"
				r2.URL = &u
				fileServer.ServeHTTP(w, r2)
				return
			}
			if strings.HasPrefix(path, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				w.Header().Set("X-Content-Type-Options", "nosniff")
			}
			if ext := strings.ToLower(strings.TrimPrefix(filepathExt(path), ".")); ext != "" {
				if contentType := mime.TypeByExtension("." + ext); contentType != "" {
					w.Header().Set("Content-Type", contentType)
				}
			}
			fileServer.ServeHTTP(w, r)
		})
	}

	var handler http.Handler = mux
	if s.token != "" {
		handler = s.authMiddleware(handler)
	}
	// Browsers must not be able to drive this API from another site. Cross-origin
	// protection rejects unsafe cross-site requests (CSRF), and the Host check
	// defeats DNS rebinding against a loopback listener, where an attacker's
	// hostname resolves to 127.0.0.1 and the browser treats it as same-origin.
	handler = http.NewCrossOriginProtection().Handler(handler)
	if isLoopbackListen(s.opts.Listen) {
		handler = loopbackHostMiddleware(handler)
	}
	// Keep route normalization and the server-instance header outside auth so
	// even rejected/diagnostic requests identify the process that answered.
	handler = s.routeStabilityMiddleware(handler)
	if s.opts.Debug {
		handler = s.debugMiddleware(handler)
	}
	return handler
}

func (s *Server) handleRemotes(w http.ResponseWriter, _ *http.Request) {
	snapshot := s.readModel.Snapshot()
	names := make([]string, 0, len(s.cfg.Remotes))
	for name := range s.cfg.Remotes {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]RemoteDTO, 0, len(names))
	for _, name := range names {
		remote := s.cfg.Remotes[name]
		out = append(out, RemoteDTO{
			Name:      name,
			Type:      remote.Type,
			URL:       remote.URL,
			GroupPath: remote.GroupPath,
			Active:    name == snapshot.Remote,
		})
	}
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, out)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	snap := s.readModel.Snapshot()
	writeJSONRevision(w, http.StatusOK, snap.Revision, map[string]any{
		"status": "ok", "revision": snap.Revision, "loadedAt": snap.LoadedAt, "serverId": s.instanceID,
	})
}

func (s *Server) handlePortfolio(w http.ResponseWriter, _ *http.Request) {
	snap := s.readModel.Snapshot()
	writeJSONRevision(w, http.StatusOK, snap.Revision, projectPortfolio(s.cfg, snap))
}

func (s *Server) handleGraph(w http.ResponseWriter, _ *http.Request) {
	snap := s.readModel.Snapshot()
	writeJSONRevision(w, http.StatusOK, snap.Revision, projectGraph(s.cfg, snap))
}

func (s *Server) handleProjects(w http.ResponseWriter, _ *http.Request) {
	snap := s.readModel.Snapshot()
	out := make([]ProjectDTO, 0, len(snap.Projects))
	for _, project := range snap.Projects {
		out = append(out, projectDTO(s.cfg, snap.Remote, project))
	}
	writeJSONRevision(w, http.StatusOK, snap.Revision, out)
}

func (s *Server) handleProject(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	snap := s.readModel.Snapshot()
	for _, project := range snap.Projects {
		if project.ID == id {
			writeJSONRevision(w, http.StatusOK, snap.Revision, projectDTO(s.cfg, snap.Remote, project))
			return
		}
	}
	writeProblem(w, http.StatusNotFound, "project not found")
}

func (s *Server) handleEpics(w http.ResponseWriter, _ *http.Request) {
	s.handleWorkItemList(w, domain.KindEpic)
}

func (s *Server) handleIssues(w http.ResponseWriter, _ *http.Request) {
	s.handleWorkItemList(w, domain.KindIssue)
}

func (s *Server) handleWorkItemList(w http.ResponseWriter, kind domain.Kind) {
	snap := s.readModel.Snapshot()
	items := snap.Epics
	if kind == domain.KindIssue {
		items = snap.Issues
	}
	out := make([]WorkItemDTO, 0, len(items))
	for _, item := range items {
		out = append(out, workItemDTO(s.cfg, snap, item))
	}
	writeJSONRevision(w, http.StatusOK, snap.Revision, out)
}

func (s *Server) handleEpic(w http.ResponseWriter, r *http.Request) {
	s.handleWorkItem(w, r, domain.KindEpic)
}

func (s *Server) handleIssue(w http.ResponseWriter, r *http.Request) {
	s.handleWorkItem(w, r, domain.KindIssue)
}

func (s *Server) handleWorkItem(w http.ResponseWriter, r *http.Request, kind domain.Kind) {
	ref := strings.TrimSpace(r.PathValue("id"))
	snap := s.readModel.Snapshot()
	if snap.Index == nil {
		writeProblem(w, http.StatusNotFound, "work item not found")
		return
	}
	item := snap.Index.Item(ref)
	if item == nil || item.Kind != kind {
		writeProblem(w, http.StatusNotFound, string(kind)+" not found")
		return
	}
	writeJSONRevision(w, http.StatusOK, snap.Revision, s.workItemDetailDTO(r.Context(), snap, item))
}

func (s *Server) handleMilestones(w http.ResponseWriter, _ *http.Request) {
	snap := s.readModel.Snapshot()
	out := make([]MilestoneDTO, 0, len(snap.Milestones))
	for _, milestone := range snap.Milestones {
		out = append(out, milestoneDTO(s.cfg, snap.Remote, milestone))
	}
	writeJSONRevision(w, http.StatusOK, snap.Revision, out)
}

func (s *Server) handleMilestone(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.PathValue("id"))
	snap := s.readModel.Snapshot()
	if snap.Index != nil {
		if milestone := snap.Index.Milestone(ref); milestone != nil {
			writeJSONRevision(w, http.StatusOK, snap.Revision, milestoneDTO(s.cfg, snap.Remote, milestone))
			return
		}
	}
	writeProblem(w, http.StatusNotFound, "milestone not found")
}

func (s *Server) handleMilestonesView(w http.ResponseWriter, _ *http.Request) {
	snap := s.readModel.Snapshot()
	writeJSONRevision(w, http.StatusOK, snap.Revision, projectMilestonesView(s.cfg, snap))
}

func (s *Server) handleMilestoneView(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.PathValue("id"))
	snap := s.readModel.Snapshot()
	if snap.Index != nil {
		if milestone := snap.Index.Milestone(ref); milestone != nil {
			writeJSONRevision(w, http.StatusOK, snap.Revision, milestoneViewDTO(s.cfg, snap, milestone))
			return
		}
	}
	writeProblem(w, http.StatusNotFound, "milestone not found")
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	snap := s.readModel.Snapshot()
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeJSONRevision(w, http.StatusOK, snap.Revision, []portfoliosearch.Result{})
		return
	}
	filters := portfoliosearch.Filters{
		State:   strings.TrimSpace(r.URL.Query().Get("state")),
		Project: strings.TrimSpace(r.URL.Query().Get("project")),
		Label:   strings.TrimSpace(r.URL.Query().Get("label")),
	}
	switch strings.TrimSpace(r.URL.Query().Get("kind")) {
	case "issue":
		filters.Kind = domain.KindIssue
	case "epic":
		filters.Kind = domain.KindEpic
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			filters.Limit = n
		}
	}
	literal := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("literal")), "true")
	if literal {
		query = portfoliosearch.LiteralQuery(query)
	}
	results, err := s.readModel.Search(r.Context(), query, filters)
	if err != nil && !literal && r.Context().Err() == nil {
		// Everyday input such as "oauth-callback", "c++" or a stray quote is
		// not valid FTS5 syntax. Retry it as plain words rather than failing,
		// so FTS operators keep working for those who use them.
		results, err = s.readModel.Search(r.Context(), portfoliosearch.LiteralQuery(query), filters)
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]SearchResultDTO, 0, len(results))
	for _, result := range results {
		out = append(out, SearchResultDTO{
			ID: result.ID, Slug: result.Slug, Kind: result.Kind,
			Title: result.Title, Project: result.Project, State: result.State,
			Parent: result.Parent, Path: result.Path,
			Description: result.Description, Rank: result.Rank,
		})
	}
	writeJSONRevision(w, http.StatusOK, snap.Revision, out)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeProblem(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	events, cancel := s.events.subscribe()
	defer cancel()

	snap := s.readModel.Snapshot()
	initial := Event{
		Type: "portfolio.ready", Revision: snap.Revision, Time: time.Now().UTC(),
	}
	if err := writeSSE(w, initial); err != nil {
		return
	}
	flusher.Flush()

	keepAlive := time.NewTicker(10 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case event, ok := <-events:
			if !ok {
				return
			}
			if err := writeSSE(w, event); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSSE(w http.ResponseWriter, event Event) error {
	raw, err := encodeSSEData(event)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\n", event.Type); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeProblem(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]any{
		"type":   "about:blank",
		"title":  http.StatusText(status),
		"status": status,
		"detail": detail,
	})
}

func resolveRemote(cfg config.Config, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		if _, ok := cfg.Remotes[requested]; !ok {
			return "", fmt.Errorf("remote %q is not configured", requested)
		}
		return requested, nil
	}
	if len(cfg.Remotes) == 1 {
		for name := range cfg.Remotes {
			return name, nil
		}
	}
	// A server can still expose a fully useful local portfolio when zero or
	// multiple GitLab remotes exist; remote links are simply omitted.
	return "", nil
}

func isLoopbackListen(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	host = strings.TrimSpace(host)
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

type responseStatusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *responseStatusRecorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *responseStatusRecorder) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(body)
}

func (w *responseStatusRecorder) Flush() {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (s *Server) routeStabilityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Portfolio-Server-ID", s.instanceID)

		// API clients and some reverse proxies occasionally re-request an
		// endpoint with a trailing slash. Go's method-aware ServeMux patterns
		// are exact for routes such as "GET /api/v1/events", so the extra slash
		// would otherwise fall through to 404.
		if strings.HasPrefix(r.URL.Path, "/api/") && len(r.URL.Path) > 1 {
			canonical := strings.TrimRight(r.URL.Path, "/")
			if canonical == "" {
				canonical = "/"
			}
			if canonical != r.URL.Path {
				r2 := r.Clone(r.Context())
				u := *r.URL
				u.Path = canonical
				u.RawPath = ""
				r2.URL = &u
				next.ServeHTTP(w, r2)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		const prefix = "Bearer "
		if !strings.HasPrefix(auth, prefix) ||
			subtle.ConstantTimeCompare([]byte(strings.TrimSpace(strings.TrimPrefix(auth, prefix))), []byte(s.token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="portfolio-server"`)
			writeProblem(w, http.StatusUnauthorized, "missing or invalid bearer token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// loopbackHostMiddleware only serves requests addressed to a loopback host
// name. A server bound to 127.0.0.1 is otherwise reachable from any web page
// through DNS rebinding, which would let that page read the portfolio and
// trigger mutations or GitLab synchronization.
func loopbackHostMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHost(r.Host) {
			writeProblem(w, http.StatusMisdirectedRequest, "host is not allowed; use localhost or 127.0.0.1")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) debugMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &responseStatusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		s.opts.Logger.Printf(
			"%s %s -> %d %s server=%s",
			r.Method,
			safeRequestURL(r.URL),
			status,
			time.Since(start).Round(time.Millisecond),
			s.instanceID,
		)
	})
}

func safeRequestURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	copy := *u
	copy.RawQuery = ""
	return copy.String()
}

func browserAddress(addr net.Addr) string {
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

func openBrowser(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	return cmd.Start()
}

func filepathExt(path string) string {
	idx := strings.LastIndexByte(path, '.')
	if idx < 0 {
		return ""
	}
	return path[idx:]
}

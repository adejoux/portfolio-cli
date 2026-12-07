package sync

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
)

// fakeGitLab is a small in-memory GitLab used to exercise Applier.Apply end to
// end. It understands the GraphQL operations and REST endpoints the applier
// uses and lets tests inject per-item failures.
type fakeGitLab struct {
	t      *testing.T
	server *httptest.Server

	mu       gosync.Mutex
	nextIID  int
	items    map[string]*fakeWorkItem // keyed by global ID
	labels   map[string]int           // label name -> ID (project and group scope)
	users    map[string]int           // username -> ID
	statuses map[string]string        // status name -> ID

	milestones map[int]*fakeMilestone

	// Failure injection.
	milestoneCreateStatus map[string]int    // title -> HTTP status for the create
	milestoneCloseStatus  map[string]int    // title -> HTTP status for a close
	createErrors          map[string]string // title -> GitLab mutation error
	updateErrors          map[string]string // global ID -> GitLab mutation error
	finalizeErrors        map[string]string // title -> error on the post-create update
	httpStatus            map[string]int    // operation name -> HTTP status to return

	calls map[string]int
	// summarized lists the IDs read by summary batches.
	summarized []string

	// latency simulates the network round trip of a real GitLab; requests are
	// served concurrently while they wait.
	latency time.Duration
	// inFlight / maxInFlight track request concurrency.
	inFlight, maxInFlight int
}

type fakeMilestone struct {
	ID, IID      int
	Title, State string
	UpdatedAt    time.Time
}

type fakeWorkItem struct {
	ID, IID, Title, State, Description, Kind string
	Labels                                   []string
	ParentID                                 string
	UpdatedAt                                time.Time
}

func newFakeGitLab(t *testing.T) *fakeGitLab {
	t.Helper()
	f := &fakeGitLab{
		t: t, nextIID: 100,
		items:          map[string]*fakeWorkItem{},
		labels:         map[string]int{"backend": 1, "frontend": 2},
		users:          map[string]int{"alice": 10, "bob": 11},
		statuses:       map[string]string{"In progress": "gid://gitlab/WorkItems::Statuses::Status/2"},
		createErrors:   map[string]string{},
		updateErrors:   map[string]string{},
		finalizeErrors: map[string]string{},
		httpStatus:     map[string]int{},
		calls:          map[string]int{},

		milestones:            map[int]*fakeMilestone{},
		milestoneCreateStatus: map[string]int{},
		milestoneCloseStatus:  map[string]int{},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeGitLab) count(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[op]
}

// addRemote registers an existing GitLab work item and returns its global ID.
func (f *fakeGitLab) addRemote(kind, title, state string, labels ...string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextIID++
	id := fmt.Sprintf("gid://gitlab/WorkItem/%d", f.nextIID)
	f.items[id] = &fakeWorkItem{
		ID: id, IID: strconv.Itoa(f.nextIID), Title: title, State: state, Kind: kind,
		Labels: labels, UpdatedAt: time.Now().UTC().Add(-time.Hour).Truncate(time.Second),
	}
	return id
}

func (f *fakeGitLab) item(id string) *fakeWorkItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.items[id]
}

func (f *fakeGitLab) itemByTitle(title string) *fakeWorkItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, item := range f.items {
		if item.Title == title {
			return item
		}
	}
	return nil
}

var operationNameRx = regexp.MustCompile(`^\s*(?:query|mutation)\s+(\w+)`)

func (f *fakeGitLab) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.inFlight++
	f.maxInFlight = max(f.maxInFlight, f.inFlight)
	latency := f.latency
	f.mu.Unlock()
	if latency > 0 {
		time.Sleep(latency)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	defer func() { f.inFlight-- }()

	switch {
	case strings.HasSuffix(r.URL.Path, "/labels"):
		f.calls["labels"]++
		f.serveLabels(w, r)
		return
	case r.URL.Path == "/api/v4/users":
		f.calls["users"]++
		username := r.URL.Query().Get("username")
		if id, ok := f.users[username]; ok {
			writeFakeJSON(w, []map[string]any{{"id": id, "username": username}})
			return
		}
		writeFakeJSON(w, []any{})
		return
	case strings.HasPrefix(r.URL.Path, "/api/v4/groups/acme/milestones"):
		f.serveMilestones(w, r)
		return
	case r.URL.Path == "/api/graphql":
	default:
		f.t.Errorf("fake GitLab: unexpected request %s %s", r.Method, r.URL)
		http.NotFound(w, r)
		return
	}

	var req struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	body, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(body, &req); err != nil {
		f.t.Errorf("fake GitLab: bad GraphQL body: %v", err)
		return
	}
	op := ""
	if m := operationNameRx.FindStringSubmatch(req.Query); m != nil {
		op = m[1]
	}
	f.calls[op]++
	if status, ok := f.httpStatus[op]; ok {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"message":"injected failure"}`))
		return
	}

	switch op {
	case "WorkItemTypes":
		writeFakeJSON(w, map[string]any{"data": map[string]any{"namespace": map[string]any{"workItemTypes": map[string]any{"nodes": []any{
			map[string]any{"id": "gid://gitlab/WorkItems::Type/1", "name": "Issue"},
			map[string]any{"id": "gid://gitlab/WorkItems::Type/8", "name": "Epic"},
		}}}}})
	case "AllowedStatuses":
		nodes := []any{}
		for name, id := range f.statuses {
			nodes = append(nodes, map[string]any{"id": id, "name": name})
		}
		writeFakeJSON(w, map[string]any{"data": map[string]any{"workItemAllowedStatuses": map[string]any{"nodes": nodes}}})
	case "WorkItemsBatchSummary", "WorkItemsBatchDetails":
		data := map[string]any{}
		for i := 0; ; i++ {
			id, ok := req.Variables["id"+strconv.Itoa(i)].(string)
			if !ok {
				break
			}
			if op == "WorkItemsBatchSummary" {
				f.summarized = append(f.summarized, id)
			}
			if item, exists := f.items[id]; exists {
				data["w"+strconv.Itoa(i)] = f.render(item)
			} else {
				data["w"+strconv.Itoa(i)] = nil
			}
		}
		writeFakeJSON(w, map[string]any{"data": data})
	case "UpdatedGroupWorkItems":
		// Every item, most recently updated first, in one page. Like GitLab,
		// project items are left out unless descendants are included.
		var nodes []any
		if !strings.Contains(req.Query, "includeDescendants: true") {
			writeFakeJSON(w, map[string]any{"data": map[string]any{"group": map[string]any{"workItems": map[string]any{
				"nodes": []any{}, "pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
			}}}})
			return
		}
		for _, item := range f.items {
			nodes = append(nodes, map[string]any{
				"id": item.ID, "iid": item.IID, "title": item.Title, "state": item.State,
				"createdAt": item.UpdatedAt.Format(time.RFC3339), "updatedAt": item.UpdatedAt.Format(time.RFC3339),
				"workItemType": map[string]any{"name": item.Kind}, "namespace": map[string]any{"fullPath": "acme/api"},
			})
		}
		sort.Slice(nodes, func(i, j int) bool {
			return nodes[i].(map[string]any)["updatedAt"].(string) > nodes[j].(map[string]any)["updatedAt"].(string)
		})
		writeFakeJSON(w, map[string]any{"data": map[string]any{"group": map[string]any{"workItems": map[string]any{
			"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
		}}}})
	case "CreateWorkItem":
		f.create(w, req.Variables["input"].(map[string]any))
	case "UpdateWorkItem":
		f.update(w, req.Variables["input"].(map[string]any))
	default:
		f.t.Errorf("fake GitLab: unhandled GraphQL operation %q", op)
		writeFakeJSON(w, map[string]any{"data": map[string]any{}})
	}
}

func (f *fakeGitLab) milestoneByTitle(title string) *fakeMilestone {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.milestones {
		if m.Title == title {
			return m
		}
	}
	return nil
}

func (f *fakeGitLab) serveMilestones(w http.ResponseWriter, r *http.Request) {
	render := func(m *fakeMilestone) map[string]any {
		return map[string]any{"id": m.ID, "iid": m.IID, "title": m.Title, "state": m.State, "updated_at": m.UpdatedAt.Format(time.RFC3339)}
	}
	var body map[string]any
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	switch r.Method {
	case http.MethodGet:
		f.calls["milestones.list"]++
		out := []any{}
		if page := r.URL.Query().Get("page"); page == "" || page == "1" {
			for _, m := range f.milestones {
				out = append(out, render(m))
			}
		}
		writeFakeJSON(w, out)
	case http.MethodPost:
		f.calls["milestones.create"]++
		title, _ := body["title"].(string)
		if status, ok := f.milestoneCreateStatus[title]; ok {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":{"title":["has already been taken"]}}`))
			return
		}
		f.nextIID++
		m := &fakeMilestone{ID: 9000 + f.nextIID, IID: f.nextIID, Title: title, State: "active", UpdatedAt: time.Now().UTC().Truncate(time.Second)}
		f.milestones[m.ID] = m
		writeFakeJSON(w, render(m))
	case http.MethodPut:
		f.calls["milestones.update"]++
		id, _ := strconv.Atoi(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		m, ok := f.milestones[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if body["state_event"] == "close" {
			if status, failing := f.milestoneCloseStatus[m.Title]; failing {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"message":"injected failure"}`))
				return
			}
			m.State = "closed"
		} else if body["state_event"] == "activate" {
			m.State = "active"
		}
		if title, ok := body["title"].(string); ok {
			m.Title = title
		}
		m.UpdatedAt = time.Now().UTC().Truncate(time.Second)
		writeFakeJSON(w, render(m))
	}
}

func (f *fakeGitLab) serveLabels(w http.ResponseWriter, r *http.Request) {
	search := r.URL.Query().Get("search")
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if perPage <= 0 {
		perPage = 20 // GitLab's default page size
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	var names []string
	for name := range f.labels {
		// GitLab's label search ignores case.
		if strings.Contains(strings.ToLower(name), strings.ToLower(search)) {
			names = append(names, name)
		}
	}
	// Exact matches sort last, as GitLab does not rank them first.
	sortFakeLabels(names, search)
	start, end := (page-1)*perPage, page*perPage
	if start > len(names) {
		start = len(names)
	}
	if end > len(names) {
		end = len(names)
	}
	if end < len(names) {
		w.Header().Set("X-Next-Page", strconv.Itoa(page+1))
	}
	out := []map[string]any{}
	for _, name := range names[start:end] {
		out = append(out, map[string]any{"id": f.labels[name], "name": name})
	}
	writeFakeJSON(w, out)
}

func sortFakeLabels(names []string, exact string) {
	for i := range names {
		for j := i + 1; j < len(names); j++ {
			if names[i] == exact || (names[j] != exact && names[j] < names[i]) {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
}

func (f *fakeGitLab) create(w http.ResponseWriter, input map[string]any) {
	title, _ := input["title"].(string)
	if msg, ok := f.createErrors[title]; ok {
		writeFakeJSON(w, map[string]any{"data": map[string]any{"workItemCreate": map[string]any{"errors": []string{msg}, "workItem": nil}}})
		return
	}
	f.nextIID++
	id := fmt.Sprintf("gid://gitlab/WorkItem/%d", f.nextIID)
	kind := "Issue"
	if input["workItemTypeId"] == "gid://gitlab/WorkItems::Type/8" {
		kind = "Epic"
	}
	item := &fakeWorkItem{ID: id, IID: strconv.Itoa(f.nextIID), Title: title, State: "OPEN", Kind: kind, UpdatedAt: time.Now().UTC().Truncate(time.Second)}
	if widget, ok := input["descriptionWidget"].(map[string]any); ok {
		item.Description, _ = widget["description"].(string)
	}
	if widget, ok := input["hierarchyWidget"].(map[string]any); ok {
		item.ParentID, _ = widget["parentId"].(string)
	}
	if widget, ok := input["labelsWidget"].(map[string]any); ok {
		item.Labels = f.labelNames(widget["labelIds"])
	}
	f.items[id] = item
	writeFakeJSON(w, map[string]any{"data": map[string]any{"workItemCreate": map[string]any{"errors": []string{}, "workItem": f.render(item)}}})
}

func (f *fakeGitLab) update(w http.ResponseWriter, input map[string]any) {
	id, _ := input["id"].(string)
	item, ok := f.items[id]
	if !ok {
		writeFakeJSON(w, map[string]any{"errors": []any{map[string]any{"message": "The resource that you are attempting to access does not exist or you don't have permission to perform this action"}}})
		return
	}
	if msg, failing := f.updateErrors[id]; failing {
		writeFakeJSON(w, map[string]any{"data": map[string]any{"workItemUpdate": map[string]any{"errors": []string{msg}, "workItem": nil}}})
		return
	}
	if msg, failing := f.finalizeErrors[item.Title]; failing {
		writeFakeJSON(w, map[string]any{"data": map[string]any{"workItemUpdate": map[string]any{"errors": []string{msg}, "workItem": nil}}})
		return
	}
	if title, ok := input["title"].(string); ok {
		item.Title = title
	}
	if widget, ok := input["descriptionWidget"].(map[string]any); ok {
		item.Description, _ = widget["description"].(string)
	}
	if widget, ok := input["hierarchyWidget"].(map[string]any); ok {
		item.ParentID, _ = widget["parentId"].(string)
	}
	switch input["stateEvent"] {
	case "CLOSE":
		item.State = "CLOSED"
	case "REOPEN":
		item.State = "OPEN"
	}
	if widget, ok := input["labelsWidget"].(map[string]any); ok {
		remove := map[string]bool{}
		for _, name := range f.labelNames(widget["removeLabelIds"]) {
			remove[name] = true
		}
		kept := []string{}
		for _, name := range item.Labels {
			if !remove[name] {
				kept = append(kept, name)
			}
		}
		item.Labels = append(kept, f.labelNames(widget["addLabelIds"])...)
	}
	item.UpdatedAt = time.Now().UTC().Truncate(time.Second)
	writeFakeJSON(w, map[string]any{"data": map[string]any{"workItemUpdate": map[string]any{"errors": []string{}, "workItem": f.render(item)}}})
}

func (f *fakeGitLab) labelNames(raw any) []string {
	ids, _ := raw.([]any)
	var names []string
	for _, rawID := range ids {
		gid, _ := rawID.(string)
		n, _ := strconv.Atoi(gid[strings.LastIndex(gid, "/")+1:])
		for name, id := range f.labels {
			if id == n {
				names = append(names, name)
			}
		}
	}
	return names
}

func (f *fakeGitLab) render(item *fakeWorkItem) map[string]any {
	labels := []any{}
	for _, name := range item.Labels {
		labels = append(labels, map[string]any{"id": fmt.Sprintf("gid://gitlab/ProjectLabel/%d", f.labels[name]), "title": name})
	}
	widgets := []any{
		map[string]any{"description": item.Description},
		map[string]any{"labels": map[string]any{"nodes": labels}},
		map[string]any{"assignees": map[string]any{"nodes": []any{}}},
	}
	if item.ParentID != "" {
		widgets = append(widgets, map[string]any{"parent": map[string]any{"id": item.ParentID}})
	}
	return map[string]any{
		"id": item.ID, "iid": item.IID, "title": item.Title, "state": item.State,
		"createdAt": item.UpdatedAt.Format(time.RFC3339), "updatedAt": item.UpdatedAt.Format(time.RFC3339),
		"webUrl":       "https://gitlab.example/acme/api/-/work_items/" + item.IID,
		"namespace":    map[string]any{"fullPath": "acme/api"},
		"workItemType": map[string]any{"name": item.Kind},
		"widgets":      widgets,
	}
}

func writeFakeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

// applyFixture is a portfolio wired to a fakeGitLab.
type applyFixture struct {
	gitlab   *fakeGitLab
	cfg      config.Config
	repo     *markdown.Repository
	projects *markdown.ProjectRepository
	store    *Store
}

func newApplyFixture(t *testing.T) *applyFixture {
	t.Helper()
	gl := newFakeGitLab(t)
	t.Setenv("FAKE_GITLAB_TOKEN", "secret")
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	cfg.Remotes = map[string]config.Remote{"gl": {
		Type: "gitlab", URL: gl.server.URL, TokenEnv: "FAKE_GITLAB_TOKEN", GroupPath: "acme",
	}}
	f := &applyFixture{
		gitlab: gl, cfg: cfg, repo: markdown.New(cfg),
		projects: markdown.NewProjectRepository(cfg), store: NewStore(cfg.Storage.Root),
	}
	now := time.Now().UTC()
	if err := f.projects.Save(&domain.Project{
		ID: "api", Name: "API", GitLab: domain.ProjectGitLab{Remote: "gl", Path: "acme/api"},
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

// issue saves a local issue. When remoteID is set the issue mirrors and links
// that GitLab item; call baseline afterwards to record them as synchronized.
func (f *applyFixture) issue(t *testing.T, id, title string, remoteID string, mutate ...func(*domain.WorkItem)) *domain.WorkItem {
	t.Helper()
	now := time.Now().UTC()
	item := &domain.WorkItem{
		ID: id, Slug: id, Kind: domain.KindIssue, Title: title, State: "open", Project: "api",
		CreatedAt: now, UpdatedAt: now,
	}
	if remoteID != "" {
		remote := f.gitlab.item(remoteID)
		item.Remotes = map[string]domain.RemoteRef{"gl": {ID: remoteID, IID: remote.IID, Reference: "#" + remote.IID}}
		item.Labels = append([]string(nil), remote.Labels...)
		item.State = strings.ToLower(remote.State)
		item.Title = remote.Title
	}
	for _, m := range mutate {
		m(item)
	}
	if err := f.repo.Save(item); err != nil {
		t.Fatal(err)
	}
	return item
}

// baseline records the current local and GitLab states as the last
// synchronization, exactly as a successful sync would.
func (f *applyFixture) baseline(t *testing.T, items ...*domain.WorkItem) {
	t.Helper()
	snapshot, err := RemoteSnapshot(t.Context(), f.cfg, "gl", items)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.Save(snapshot); err != nil {
		t.Fatal(err)
	}
}

func (f *applyFixture) milestone(t *testing.T, id, title, state string) *domain.Milestone {
	t.Helper()
	now := time.Now().UTC()
	m := &domain.Milestone{ID: id, Slug: id, Title: title, State: state, CreatedAt: now, UpdatedAt: now}
	if err := markdown.NewMilestoneRepository(f.cfg).Save(m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (f *applyFixture) apply(t *testing.T, items []*domain.WorkItem, opts ApplyOptions) (ApplyResult, error) {
	t.Helper()
	return NewApplier(f.cfg, f.repo, f.projects, f.store).Apply(t.Context(), "gl", items, opts)
}

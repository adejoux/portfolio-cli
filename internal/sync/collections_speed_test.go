package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

// discoveryGitLab serves a tracked epic tree and tracked projects, with an
// optional per-request latency, and counts requests by operation.
type discoveryGitLab struct {
	t        *testing.T
	children map[string][]string // remote ID -> child IDs
	kinds    map[string]string   // remote ID -> "Epic" / "Issue"
	projects map[string]int      // project path -> issue count
	latency  time.Duration

	mu    gosync.Mutex
	calls map[string]int
}

func (g *discoveryGitLab) count(op string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls[op]
}

func (g *discoveryGitLab) total() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, c := range g.calls {
		n += c
	}
	return n
}

func (g *discoveryGitLab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if g.latency > 0 {
		time.Sleep(g.latency)
	}
	w.Header().Set("Content-Type", "application/json")
	if strings.HasPrefix(r.URL.Path, "/api/v4/projects/") {
		g.mu.Lock()
		g.calls["projectIssues"]++
		g.mu.Unlock()
		path := strings.TrimSuffix(strings.TrimPrefix(r.URL.EscapedPath(), "/api/v4/projects/"), "/issues")
		path = strings.ReplaceAll(path, "%2F", "/")
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		total := g.projects[path]
		var out []map[string]any
		for i := (page - 1) * perPage; i < min(total, page*perPage); i++ {
			out = append(out, map[string]any{"id": 10000 + i, "iid": i + 1, "title": fmt.Sprintf("Issue %d", i), "state": "opened"})
		}
		_ = json.NewEncoder(w).Encode(append([]map[string]any{}, out...))
		return
	}
	var req struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	op := strings.Fields(strings.TrimSpace(req.Query))[1]
	op = op[:strings.IndexAny(op+"(", "( ")]
	g.mu.Lock()
	g.calls[op]++
	g.mu.Unlock()
	childrenWidget := func(id string, all bool) map[string]any {
		ids := g.children[id]
		more := false
		if !all && len(ids) > 100 {
			ids, more = ids[:100], true
		}
		nodes := []map[string]string{}
		for _, c := range ids {
			nodes = append(nodes, map[string]string{"id": c})
		}
		return map[string]any{"children": map[string]any{"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": more}}}
	}
	if op == "WorkItemChildren" {
		id := req.Variables["id"].(string)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"workItem": map[string]any{"widgets": []any{childrenWidget(id, true)}}}})
		return
	}
	data := map[string]any{}
	for i := 0; ; i++ {
		id, ok := req.Variables["id"+strconv.Itoa(i)].(string)
		if !ok {
			break
		}
		namespace := "acme"
		if g.kinds[id] == "Issue" {
			namespace = "acme/api"
		}
		data["w"+strconv.Itoa(i)] = map[string]any{
			"id": id, "iid": strings.TrimPrefix(id, "gid://gitlab/WorkItem/"), "title": id, "state": "OPEN",
			"namespace": map[string]any{"fullPath": namespace}, "workItemType": map[string]any{"name": g.kinds[id]},
			"widgets": []any{childrenWidget(id, false)},
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

// discoveryFixture: one tracked epic with childEpics child epics of
// issuesPerEpic issues each, plus trackedProjects tracked projects of 150
// issues each (two pages).
func discoveryFixture(t *testing.T, childEpics, issuesPerEpic, trackedProjects int) (*discoveryGitLab, config.Config, []*domain.WorkItem, []*domain.Project, map[string]CollectionSnapshot) {
	t.Helper()
	g := &discoveryGitLab{t: t, children: map[string][]string{}, kinds: map[string]string{}, projects: map[string]int{}, calls: map[string]int{}}
	next := 1
	newID := func(kind string) string {
		next++
		id := "gid://gitlab/WorkItem/" + strconv.Itoa(next)
		g.kinds[id] = kind
		return id
	}
	root := newID("Epic")
	for e := 0; e < childEpics; e++ {
		epic := newID("Epic")
		g.children[root] = append(g.children[root], epic)
		for i := 0; i < issuesPerEpic; i++ {
			g.children[epic] = append(g.children[epic], newID("Issue"))
		}
	}
	server := httptest.NewServer(g)
	t.Cleanup(server.Close)
	t.Setenv("DISCOVERY_TOKEN", "secret")
	cfg := config.Default()
	cfg.Remotes = map[string]config.Remote{"gl": {Type: "gitlab", URL: server.URL, TokenEnv: "DISCOVERY_TOKEN", GroupPath: "acme"}}

	items := []*domain.WorkItem{{ID: "epc_root", Kind: domain.KindEpic, Title: "Root", Remotes: map[string]domain.RemoteRef{"gl": {ID: root, IID: "1"}}}}
	collections := map[string]CollectionSnapshot{}
	epicKey := CollectionKey(CollectionEpic, "epc_root")
	collections[epicKey] = CollectionSnapshot{Key: epicKey, Kind: CollectionEpic, LocalID: "epc_root", RemoteID: root, IncludeClosed: true}
	var projects []*domain.Project
	for p := 0; p < trackedProjects; p++ {
		path := fmt.Sprintf("acme/project-%d", p)
		g.projects[path] = 150
		id := fmt.Sprintf("project-%d", p)
		projects = append(projects, &domain.Project{ID: id, Name: id, GitLab: domain.ProjectGitLab{Remote: "gl", Path: path}})
		key := CollectionKey(CollectionProject, id)
		collections[key] = CollectionSnapshot{Key: key, Kind: CollectionProject, LocalID: id, RemotePath: path, IncludeClosed: true}
	}
	return g, cfg, items, projects, collections
}

func TestCollectionDiscoveryBatchesEachTreeLevel(t *testing.T) {
	g, cfg, items, projects, collections := discoveryFixture(t, 3, 30, 3)

	plan, err := RemoteCollectionPlanWithCollections(context.Background(), cfg, "gl", items, projects, nil, collections)
	if err != nil {
		t.Fatal(err)
	}
	epic := plan.Current[CollectionKey(CollectionEpic, "epc_root")]
	if got := len(epic.Members); got != 3+3*30 {
		t.Fatalf("epic members = %d, want %d", got, 3+3*30)
	}
	for p := 0; p < 3; p++ {
		if got := len(plan.Current[CollectionKey(CollectionProject, fmt.Sprintf("project-%d", p))].Members); got != 150 {
			t.Fatalf("project-%d members = %d, want 150", p, got)
		}
	}
	// One Children call for the root; the 93 descendants come from member
	// batches (one level of 3 epics, one level of 90 issues).
	if got := g.count("WorkItemChildren"); got != 1 {
		t.Fatalf("Children calls = %d, want 1", got)
	}
	if got := g.count("WorkItemsBatchMembers"); got > 1+(90+19)/20 {
		t.Fatalf("member batches = %d", got)
	}
}

func TestCollectionDiscoveryFollowsChildrenBeyondTheFirstPage(t *testing.T) {
	g, cfg, items, projects, collections := discoveryFixture(t, 1, 130, 0)

	plan, err := RemoteCollectionPlanWithCollections(context.Background(), cfg, "gl", items, projects, nil, collections)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(plan.Current[CollectionKey(CollectionEpic, "epc_root")].Members); got != 1+130 {
		t.Fatalf("members = %d, want %d", got, 1+130)
	}
	// Root plus the one epic whose 130 children exceed a page.
	if got := g.count("WorkItemChildren"); got != 2 {
		t.Fatalf("Children calls = %d, want 2", got)
	}
}

func TestCollectionDiscoveryReadsCollectionsConcurrently(t *testing.T) {
	if os.Getenv("SYNC_BENCH") == "" && testing.Short() {
		t.Skip("timing test")
	}
	g, cfg, items, projects, collections := discoveryFixture(t, 3, 30, 3)
	g.latency = 20 * time.Millisecond

	start := time.Now()
	if _, err := RemoteCollectionPlanWithCollections(context.Background(), cfg, "gl", items, projects, nil, collections); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	requests := g.total()
	serial := time.Duration(requests) * g.latency
	t.Logf("requests=%d elapsed=%s (sequential would be ≥ %s)", requests, elapsed.Round(time.Millisecond), serial)
	if elapsed > serial*3/4 {
		t.Fatalf("discovery took %s for %d requests of %s: reads are not concurrent", elapsed, requests, g.latency)
	}
}

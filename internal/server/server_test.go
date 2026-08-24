package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
)

func serverFixture(t *testing.T) (*Server, config.Config) {
	t.Helper()
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	cfg.Templates.IssueDefault = ""
	cfg.Templates.EpicDefault = ""
	cfg.Remotes = map[string]config.Remote{
		"gitlab-main": {
			URL:       "https://gitlab.example.com",
			GroupPath: "platform",
			TokenEnv:  "GITLAB_TOKEN",
		},
	}

	projects := markdown.NewProjectRepository(cfg)
	now := time.Now().UTC()
	project := &domain.Project{
		ID: "api", Name: "API", CreatedAt: now, UpdatedAt: now,
		GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "platform/api"},
	}
	if err := projects.Save(project); err != nil {
		t.Fatal(err)
	}

	items := markdown.New(cfg)
	epic := &domain.WorkItem{
		ID: "epc_auth", Slug: "auth", Kind: domain.KindEpic,
		Title: "Authentication", State: "open", CreatedAt: now, UpdatedAt: now,
		Description: "# Authentication\n\nEpic **content** from Markdown.",
	}
	if err := items.Save(epic); err != nil {
		t.Fatal(err)
	}
	issue := &domain.WorkItem{
		ID: "iss_oauth", Slug: "oauth", Kind: domain.KindIssue,
		Title: "OAuth callback", State: "open", Project: "api", Parent: epic.ID,
		CreatedAt: now, UpdatedAt: now,
		Description: "## Acceptance criteria\n\n- callback validates state\n- errors are traced",
	}
	if err := items.Save(issue); err != nil {
		t.Fatal(err)
	}

	srv, err := New(cfg, Options{Remote: "gitlab-main", Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.readModel.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	return srv, cfg
}

func TestGraphEndpoint(t *testing.T) {
	srv, _ := serverFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/graph", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var graph GraphResponse
	if err := json.NewDecoder(rec.Body).Decode(&graph); err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) != 2 || len(graph.Edges) != 1 {
		t.Fatalf("graph=%#v", graph)
	}
}

func TestIssueDetailEndpointReturnsMarkdownContent(t *testing.T) {
	srv, _ := serverFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/issues/iss_oauth", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var item WorkItemDTO
	if err := json.NewDecoder(rec.Body).Decode(&item); err != nil {
		t.Fatal(err)
	}
	if item.ID != "iss_oauth" {
		t.Fatalf("id=%q", item.ID)
	}
	if item.Description != "## Acceptance criteria\n\n- callback validates state\n- errors are traced" {
		t.Fatalf("description=%q", item.Description)
	}
}

func TestEpicDetailEndpointReturnsMarkdownContent(t *testing.T) {
	srv, _ := serverFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/epics/epc_auth", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var item WorkItemDTO
	if err := json.NewDecoder(rec.Body).Decode(&item); err != nil {
		t.Fatal(err)
	}
	if item.Description != "# Authentication\n\nEpic **content** from Markdown." {
		t.Fatalf("description=%q", item.Description)
	}
}

func TestEmbeddedUIIsServed(t *testing.T) {
	srv, _ := serverFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct == "" {
		t.Fatal("missing content type")
	}
}

func TestNonLoopbackRequiresToken(t *testing.T) {
	cfg := config.Default()
	if _, err := New(cfg, Options{Listen: "0.0.0.0:8080"}); err == nil {
		t.Fatal("expected non-loopback listen to require a token")
	}
}

func TestBearerAuth(t *testing.T) {
	cfg := config.Default()
	t.Setenv("PORTFOLIO_TEST_TOKEN", "secret")
	srv, err := New(cfg, Options{
		Listen:   "127.0.0.1:0",
		TokenEnv: "PORTFOLIO_TEST_TOKEN",
		NoUI:     true,
	})
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status=%d", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorized status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestFingerprintChangesWhenPortfolioFileChanges(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "one.md")
	if err := os.WriteFile(path, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := fingerprint([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	if err := os.WriteFile(path, []byte("two updated"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := fingerprint([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("fingerprint did not change")
	}
}

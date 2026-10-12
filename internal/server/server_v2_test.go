package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	portfoliosync "github.com/example/portfolio-cli/internal/sync"
)

func TestCreateIssueAPI(t *testing.T) {
	srv, _ := serverFixture(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/issues", bytes.NewBufferString(`{
		"title":"Trace OAuth callback",
		"project":"api",
		"description":"## Work\n\nAdd tracing.",
		"labels":["backend"],
		"assignees":["alice"]
	}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", `"1"`)

	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var item WorkItemDTO
	if err := json.NewDecoder(rec.Body).Decode(&item); err != nil {
		t.Fatal(err)
	}
	if item.Kind != "issue" || item.Project != "api" {
		t.Fatalf("unexpected item %#v", item)
	}
	if item.Description != "## Work\n\nAdd tracing." {
		t.Fatalf("description=%q", item.Description)
	}
	if rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("etag=%q", rec.Header().Get("ETag"))
	}
}

func TestPatchIssueRejectsStaleRevision(t *testing.T) {
	srv, _ := serverFixture(t)

	req := httptest.NewRequest(
		http.MethodPatch,
		"/api/v1/issues/iss_oauth",
		bytes.NewBufferString(`{"description":"new content"}`),
	)
	req.Header.Set("If-Match", `"999"`)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("etag=%q", rec.Header().Get("ETag"))
	}
}

func TestPatchIssueWithCurrentRevision(t *testing.T) {
	srv, _ := serverFixture(t)

	req := httptest.NewRequest(
		http.MethodPatch,
		"/api/v1/issues/iss_oauth",
		bytes.NewBufferString(`{"description":"updated from web","status":"In progress"}`),
	)
	req.Header.Set("If-Match", `"1"`)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var item WorkItemDTO
	if err := json.NewDecoder(rec.Body).Decode(&item); err != nil {
		t.Fatal(err)
	}
	if item.Description != "updated from web" || item.Status != "In progress" {
		t.Fatalf("item=%#v", item)
	}
	if rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("etag=%q", rec.Header().Get("ETag"))
	}
}

func TestCreateProjectAPI(t *testing.T) {
	srv, _ := serverFixture(t)

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/projects",
		bytes.NewBufferString(`{
			"id":"worker",
			"name":"Worker",
			"gitlabPath":"platform/worker"
		}`),
	)
	req.Header.Set("If-Match", `"1"`)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var project ProjectDTO
	if err := json.NewDecoder(rec.Body).Decode(&project); err != nil {
		t.Fatal(err)
	}
	if project.ID != "worker" || project.GitLabPath != "platform/worker" {
		t.Fatalf("project=%#v", project)
	}
}

func TestOfflineSyncPlanAPI(t *testing.T) {
	srv, _ := serverFixture(t)

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/sync/plan",
		bytes.NewBufferString(`{"remote":"gitlab-main","offline":true}`),
	)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var response SyncPlanResponse
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.Remote != "gitlab-main" {
		t.Fatalf("remote=%q", response.Remote)
	}
	if len(response.Plan.Changes) != 2 {
		t.Fatalf("changes=%#v", response.Plan.Changes)
	}
	for _, change := range response.Plan.Changes {
		if change.Action != portfoliosync.ActionCreate {
			t.Fatalf("expected create for unsynchronized fixture item, got %#v", change)
		}
	}
}

func TestOpenAPIDocumentsV2Endpoints(t *testing.T) {
	srv, _ := serverFixture(t)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	body := rec.Body.String()
	for _, path := range []string{
		"/api/v1/sync/plan",
		"/api/v1/sync/apply",
		"/api/v1/import/issues",
		"/api/v1/import/projects",
		"/api/v1/import/milestones",
		"/api/v1/projects/{id}",
		"/api/v1/milestones/{id}",
		"/api/v1/remotes/{remote}/projects",
		"/api/v1/remotes/{remote}/milestones",
		"/api/v1/remotes/{remote}/statuses",
		"/api/v1/completions",
		"/api/v1/operations/{id}",
	} {
		if !strings.Contains(body, path) {
			t.Fatalf("OpenAPI missing %s", path)
		}
	}
}

func TestOperationEndpoint(t *testing.T) {
	srv, _ := serverFixture(t)
	op := srv.operations.create("test", 2, nil)
	srv.operations.start(op.ID, "running")
	srv.operations.progress(op.ID, 1, "half")

	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/operations/"+op.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var got Operation
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "running" || got.Progress != 1 || got.Total != 2 {
		t.Fatalf("operation=%#v", got)
	}
}

func TestSyncProgressUpdatesOperationPhaseAndItem(t *testing.T) {
	srv, _ := serverFixture(t)
	op := srv.operations.create("sync.apply", portfoliosync.ProgressPhaseCount, nil)
	srv.operations.start(op.ID, "running")
	srv.operations.syncProgress(op.ID, portfoliosync.ProgressEvent{
		Phase: portfoliosync.ProgressItems, PhaseIndex: 5, PhaseCount: portfoliosync.ProgressPhaseCount,
		Current: 3, Total: 10, ItemID: "issue-3", ItemTitle: "Third issue", Message: "Synchronizing issue Third issue",
	})

	got, ok := srv.operations.get(op.ID)
	if !ok {
		t.Fatal("operation not found")
	}
	if got.Phase != string(portfoliosync.ProgressItems) || got.Progress != 4 || got.Current != 3 || got.PhaseTotal != 10 {
		t.Fatalf("operation progress = %#v", got)
	}
	if got.ItemID != "issue-3" || got.ItemTitle != "Third issue" {
		t.Fatalf("operation item = %#v", got)
	}
}

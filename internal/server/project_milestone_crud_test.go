package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func doJSONMutation(t *testing.T, srv *Server, method, path, revision, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", `"`+revision+`"`)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func TestMilestoneCRUDAPI(t *testing.T) {
	srv, _ := serverFixture(t)

	create := doJSONMutation(t, srv, http.MethodPost, "/api/v1/milestones", "1", `{
		"title":"Release 2.0",
		"slug":"release-2-0",
		"state":"active",
		"startDate":"2026-09-01",
		"dueDate":"2026-09-30",
		"description":"## Scope\n\nPlatform release."
	}`)
	if create.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	var created MilestoneDTO
	if err := json.NewDecoder(create.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Slug != "release-2-0" || created.State != "active" {
		t.Fatalf("created=%#v", created)
	}

	update := doJSONMutation(t, srv, http.MethodPatch, "/api/v1/milestones/"+created.ID, "2", `{
		"title":"Release 2.0 GA",
		"slug":"release-2-0-ga",
		"state":"closed",
		"dueDate":"2026-10-03"
	}`)
	if update.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", update.Code, update.Body.String())
	}
	var updated MilestoneDTO
	if err := json.NewDecoder(update.Body).Decode(&updated); err != nil {
		t.Fatal(err)
	}
	if updated.Title != "Release 2.0 GA" || updated.Slug != "release-2-0-ga" || updated.State != "closed" {
		t.Fatalf("updated=%#v", updated)
	}

	del := doJSONMutation(t, srv, http.MethodDelete, "/api/v1/milestones/"+created.ID, "3", "")
	if del.Code != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", del.Code, del.Body.String())
	}

	get := httptest.NewRecorder()
	srv.Handler().ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/v1/milestones/"+created.ID, nil))
	if get.Code != http.StatusNotFound {
		t.Fatalf("get after delete status=%d body=%s", get.Code, get.Body.String())
	}
}

func TestMilestoneDeleteIsProtectedWhenReferenced(t *testing.T) {
	srv, _ := serverFixture(t)

	create := doJSONMutation(t, srv, http.MethodPost, "/api/v1/milestones", "1", `{"title":"Release X"}`)
	if create.Code != http.StatusCreated {
		t.Fatalf("milestone create status=%d body=%s", create.Code, create.Body.String())
	}
	var milestone MilestoneDTO
	if err := json.NewDecoder(create.Body).Decode(&milestone); err != nil {
		t.Fatal(err)
	}

	attach := doJSONMutation(t, srv, http.MethodPatch, "/api/v1/issues/iss_oauth", "2",
		`{"milestone":"`+milestone.ID+`"}`)
	if attach.Code != http.StatusOK {
		t.Fatalf("attach status=%d body=%s", attach.Code, attach.Body.String())
	}

	del := doJSONMutation(t, srv, http.MethodDelete, "/api/v1/milestones/"+milestone.ID, "3", "")
	if del.Code != http.StatusConflict {
		t.Fatalf("delete status=%d body=%s", del.Code, del.Body.String())
	}
	if !strings.Contains(del.Body.String(), "is in use by 1 work item") {
		t.Fatalf("body=%s", del.Body.String())
	}
}

func TestMilestoneSlugRenameNormalizesWorkItemReference(t *testing.T) {
	srv, _ := serverFixture(t)

	create := doJSONMutation(t, srv, http.MethodPost, "/api/v1/milestones", "1",
		`{"title":"Release Y","slug":"release-y"}`)
	if create.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	var milestone MilestoneDTO
	if err := json.NewDecoder(create.Body).Decode(&milestone); err != nil {
		t.Fatal(err)
	}

	attach := doJSONMutation(t, srv, http.MethodPatch, "/api/v1/issues/iss_oauth", "2",
		`{"milestone":"release-y"}`)
	if attach.Code != http.StatusOK {
		t.Fatalf("attach status=%d body=%s", attach.Code, attach.Body.String())
	}

	rename := doJSONMutation(t, srv, http.MethodPatch, "/api/v1/milestones/"+milestone.ID, "3",
		`{"slug":"release-y-renamed"}`)
	if rename.Code != http.StatusOK {
		t.Fatalf("rename status=%d body=%s", rename.Code, rename.Body.String())
	}

	get := httptest.NewRecorder()
	srv.Handler().ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/v1/issues/iss_oauth", nil))
	if get.Code != http.StatusOK {
		t.Fatalf("issue status=%d body=%s", get.Code, get.Body.String())
	}
	var issue WorkItemDTO
	if err := json.NewDecoder(get.Body).Decode(&issue); err != nil {
		t.Fatal(err)
	}
	if issue.Milestone != milestone.ID {
		t.Fatalf("milestone reference=%q want stable id %q", issue.Milestone, milestone.ID)
	}
}

func TestProjectDeleteProtectionAndUnusedDelete(t *testing.T) {
	srv, _ := serverFixture(t)

	protected := doJSONMutation(t, srv, http.MethodDelete, "/api/v1/projects/api", "1", "")
	if protected.Code != http.StatusConflict {
		t.Fatalf("protected delete status=%d body=%s", protected.Code, protected.Body.String())
	}
	if !strings.Contains(protected.Body.String(), "is in use by 1 issue") {
		t.Fatalf("body=%s", protected.Body.String())
	}

	create := doJSONMutation(t, srv, http.MethodPost, "/api/v1/projects", "1", `{
		"id":"worker",
		"name":"Worker",
		"remote":"gitlab-main",
		"gitlabPath":"platform/worker",
		"issueTemplate":"issue.md",
		"labels":["backend"],
		"assignees":["alice"],
		"owners":["platform"]
	}`)
	if create.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	var project ProjectDTO
	if err := json.NewDecoder(create.Body).Decode(&project); err != nil {
		t.Fatal(err)
	}
	if project.Remote != "gitlab-main" || project.IssueTemplate != "issue.md" {
		t.Fatalf("project dto=%#v", project)
	}

	update := doJSONMutation(t, srv, http.MethodPatch, "/api/v1/projects/worker", "2",
		`{"name":"Worker Runtime","description":"Runtime project","labels":["runtime"]}`)
	if update.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", update.Code, update.Body.String())
	}

	del := doJSONMutation(t, srv, http.MethodDelete, "/api/v1/projects/worker", "3", "")
	if del.Code != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", del.Code, del.Body.String())
	}
}

func TestMilestoneDateValidation(t *testing.T) {
	srv, _ := serverFixture(t)
	rec := doJSONMutation(t, srv, http.MethodPost, "/api/v1/milestones", "1", `{
		"title":"Bad dates",
		"startDate":"2026-10-10",
		"dueDate":"2026-10-01"
	}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

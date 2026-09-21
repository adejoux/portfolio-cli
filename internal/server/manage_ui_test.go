package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRemotesEndpointDoesNotExposeTokenEnv(t *testing.T) {
	srv, _ := serverFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/remotes", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var remotes []RemoteDTO
	if err := json.NewDecoder(rec.Body).Decode(&remotes); err != nil {
		t.Fatal(err)
	}
	if len(remotes) != 1 {
		t.Fatalf("remotes=%#v", remotes)
	}
	if remotes[0].Name != "gitlab-main" || !remotes[0].Active {
		t.Fatalf("remote=%#v", remotes[0])
	}
	if strings.Contains(rec.Body.String(), "GITLAB_TOKEN") || strings.Contains(rec.Body.String(), "token_env") {
		t.Fatalf("remote response leaked token environment metadata: %s", rec.Body.String())
	}
}

func TestEmbeddedUIContainsManageActions(t *testing.T) {
	srv, _ := serverFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, expected := range []string{
		`id="create-item"`,
		`id="import-gitlab"`,
		`id="view-issues"`,
		`id="view-epics"`,
		`id="view-projects"`,
		`id="view-board"`,
		`id="board-view"`,
		`id="work-items-view"`,
		`Sync plan`,
		`Milestones`,
	} {
		if !strings.Contains(body, expected) {
			t.Fatalf("embedded UI missing %q", expected)
		}
	}

	jsReq := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	jsRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(jsRec, jsReq)
	if jsRec.Code != http.StatusOK {
		t.Fatalf("app.js status=%d body=%s", jsRec.Code, jsRec.Body.String())
	}
	if !strings.Contains(jsRec.Body.String(), `id="include-imported"`) {
		t.Fatal(`embedded app.js missing id="include-imported"`)
	}
}

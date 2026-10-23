package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestMutationRejectsNonJSONBody(t *testing.T) {
	srv, _ := serverFixture(t)

	req := newRequest(http.MethodPost, "/api/v1/issues", bytes.NewBufferString(`{"title":"forged","project":"api"}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if n := len(srv.readModel.Snapshot().Issues); n != 1 {
		t.Fatalf("issue count=%d, forged request must not create an issue", n)
	}
}

func TestCrossSiteMutationIsRejected(t *testing.T) {
	srv, _ := serverFixture(t)

	req := newRequest(http.MethodPost, "/api/v1/issues", bytes.NewBufferString(`{"title":"forged","project":"api"}`))
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Origin", "https://attacker.example")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestSameOriginMutationIsAccepted(t *testing.T) {
	srv, _ := serverFixture(t)

	req := newRequest(http.MethodPost, "/api/v1/issues", bytes.NewBufferString(`{"title":"Legit","project":"api"}`))
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestLoopbackServerRejectsForeignHost(t *testing.T) {
	srv, _ := serverFixture(t)

	// DNS rebinding: the attacker's name resolves to 127.0.0.1, so the browser
	// sends the attacker's host name and considers the request same-origin.
	req := newRequest(http.MethodGet, "/api/v1/issues", nil)
	req.Host = "rebind.attacker.example:8080"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusMisdirectedRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestIsLoopbackHost(t *testing.T) {
	for host, want := range map[string]bool{
		"127.0.0.1:8080":          true,
		"localhost:8080":          true,
		"LOCALHOST":               true,
		"app.localhost:5173":      true,
		"[::1]:8080":              true,
		"127.0.0.2":               true,
		"example.com:8080":        false,
		"127.0.0.1.attacker.test": false,
		"":                        false,
	} {
		if got := isLoopbackHost(host); got != want {
			t.Errorf("isLoopbackHost(%q)=%v want %v", host, got, want)
		}
	}
}

func TestCreateProjectRejectsPathTraversalID(t *testing.T) {
	srv, cfg := serverFixture(t)

	req := newRequest(http.MethodPost, "/api/v1/projects", bytes.NewBufferString(`{"name":"Escape","id":"../../escaped"}`))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if matches, _ := filepath.Glob(filepath.Join(cfg.Storage.Root, "*.yaml")); len(matches) != 0 {
		t.Fatalf("project file written outside the projects directory: %v", matches)
	}
}

func TestCreateMilestoneRejectsPathTraversalSlug(t *testing.T) {
	srv, _ := serverFixture(t)

	req := newRequest(http.MethodPost, "/api/v1/milestones", bytes.NewBufferString(`{"title":"Q1","slug":"../q1"}`))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCreateProjectRejectsNonMarkdownAgentsFile(t *testing.T) {
	srv, _ := serverFixture(t)

	req := newRequest(http.MethodPost, "/api/v1/projects", bytes.NewBufferString(`{"name":"Keys","workspace":"/home/user","agentsFile":".ssh/id_ed25519"}`))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

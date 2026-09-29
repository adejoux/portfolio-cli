package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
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
	if !strings.Contains(body, `id="app"`) {
		t.Fatal("embedded UI is missing the Svelte mount point")
	}

	match := regexp.MustCompile(`<script[^>]+src="([^"]+\.js)"`).FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("embedded UI has no JavaScript asset: %s", body)
	}
	jsReq := httptest.NewRequest(http.MethodGet, match[1], nil)
	jsRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(jsRec, jsReq)
	if jsRec.Code != http.StatusOK {
		t.Fatalf("UI JavaScript status=%d body=%s", jsRec.Code, jsRec.Body.String())
	}
	for _, expected := range []string{
		"Import GitLab", "Sync plan", "Milestones", "Weight",
		"New + updates", "Retry failures", "Update available",
	} {
		if !strings.Contains(jsRec.Body.String(), expected) {
			t.Fatalf("embedded UI JavaScript missing %q", expected)
		}
	}
}

func TestEmbeddedUIMissingAssetDoesNotFallBackToHTML(t *testing.T) {
	srv, _ := serverFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/assets/missing-bundle.js", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("missing JavaScript asset returned HTML: content-type=%q", rec.Header().Get("Content-Type"))
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options=%q", got)
	}
}

func TestEmbeddedUIEntryPointIsNotCached(t *testing.T) {
	srv, _ := serverFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Fatalf("Cache-Control=%q", got)
	}
}

package server

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAPITrailingSlashIsCanonicalized(t *testing.T) {
	srv, _ := serverFixture(t)

	for _, path := range []string{
		"/api/v1/milestones/",
		"/api/v1/health/",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("X-Portfolio-Server-ID") == "" {
			t.Fatalf("%s missing X-Portfolio-Server-ID", path)
		}
	}
}

func TestEventsTrailingSlashKeepsSSE(t *testing.T) {
	srv, _ := serverFixture(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/events/", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Fatalf("content-type=%q", got)
	}
	if !strings.Contains(rec.Body.String(), "event: portfolio.ready") {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

func TestDebugMiddlewarePreservesSSEFlusher(t *testing.T) {
	_, cfg := serverFixture(t)

	srv, err := New(cfg, Options{
		Remote: "gitlab-main",
		Listen: "127.0.0.1:0",
		Debug:  true,
		Logger: log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.readModel.Load(context.Background()); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("content-type=%q", rec.Header().Get("Content-Type"))
	}
}

func TestHealthIdentifiesServerInstance(t *testing.T) {
	srv, _ := serverFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var payload struct {
		ServerID string `json:"serverId"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.ServerID == "" {
		t.Fatal("health serverId is empty")
	}
	if header := rec.Header().Get("X-Portfolio-Server-ID"); header != payload.ServerID {
		t.Fatalf("header server id=%q payload=%q", header, payload.ServerID)
	}
}

func TestUnknownAPI404IncludesInstanceDiagnostics(t *testing.T) {
	srv, _ := serverFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/not-a-route", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Portfolio-Server-ID") == "" {
		t.Fatal("missing X-Portfolio-Server-ID")
	}
	if !strings.Contains(rec.Body.String(), `"detail":"API route not found"`) {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

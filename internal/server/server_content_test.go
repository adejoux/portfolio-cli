package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
)

func TestDetailEndpointReadsCurrentMarkdownBodyFromDisk(t *testing.T) {
	srv, cfg := serverFixture(t)

	before := srv.readModel.Snapshot()
	item := before.Index.Item("iss_oauth")
	if item == nil {
		t.Fatal("fixture issue missing")
	}
	if item.Description == "edited after read-model load" {
		t.Fatal("fixture unexpectedly already contains edited content")
	}

	// Edit the Markdown through another repository instance without reloading
	// the server read model. The detail endpoint must still return current disk
	// content immediately, before the watcher advances the revision.
	repo := markdown.New(cfg)
	diskItem, err := repo.Find(domain.KindIssue, "iss_oauth")
	if err != nil {
		t.Fatal(err)
	}
	diskItem.Description = "edited after read-model load\n\nsecond paragraph"
	if err := repo.Save(diskItem); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/issues/iss_oauth", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var detail WorkItemDTO
	if err := json.NewDecoder(rec.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	if detail.Content != "edited after read-model load\n\nsecond paragraph" {
		t.Fatalf("content=%q", detail.Content)
	}
	if detail.Description != detail.Content {
		t.Fatalf("description alias=%q content=%q", detail.Description, detail.Content)
	}
	if detail.ContentSource != "markdown" {
		t.Fatalf("content source=%q", detail.ContentSource)
	}
}

func TestReadMarkdownBodyPreservesHorizontalRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "issue.md")
	raw := "---\nid: iss_1\nkind: issue\n---\n\n# Heading\n\nbefore\n\n---\n\nafter\n"
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	body, err := readMarkdownBody(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "# Heading\n\nbefore\n\n---\n\nafter"
	if body != want {
		t.Fatalf("body=%q want=%q", body, want)
	}
}

package gitlab

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRepositoryFileReadsDefaultBranchAndRevision(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ref") != "HEAD" {
			t.Fatalf("ref=%q", r.URL.Query().Get("ref"))
		}
		if !strings.Contains(r.URL.EscapedPath(), "acme%2Fapi") || !strings.Contains(r.URL.EscapedPath(), "docs%2FAGENTS.md") {
			t.Fatalf("path=%s", r.URL.EscapedPath())
		}
		if r.Header.Get("PRIVATE-TOKEN") != "secret" {
			t.Fatalf("missing token")
		}
		w.Header().Set("X-Gitlab-Last-Commit-Id", "abc123")
		_, _ = w.Write([]byte("project rules"))
	}))
	defer server.Close()
	client, err := NewWithHTTP(server.URL, "secret", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	raw, revision, err := client.RepositoryFile(context.Background(), "acme/api", "docs/AGENTS.md", "", 1024)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "project rules" || revision != "abc123" {
		t.Fatalf("raw=%q revision=%q", raw, revision)
	}
}

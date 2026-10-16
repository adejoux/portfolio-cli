package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/example/portfolio-cli/internal/config"
)

func TestLLMContextPreview(t *testing.T) {
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	cfg.Templates.IssueDefault, cfg.Templates.EpicDefault = "", ""
	cfg.Authoring.AgentsContext.Enabled = true
	if err := os.WriteFile(filepath.Join(cfg.Storage.Root, "AGENTS.md"), []byte("Use precise acceptance criteria."), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, err := New(cfg, Options{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/llm/context", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Use precise acceptance criteria.")) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestLLMStatusDisabled(t *testing.T) {
	srv, _ := serverFixture(t)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/llm/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var got map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got["enabled"] != false || got["available"] != false {
		t.Fatalf("status=%v", got)
	}
}

func TestLLMDraftReturnsProposalWithoutMutation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"title\":\"Trace OAuth callbacks\",\"description\":\"## Outcome\\nAdd traces.\",\"labels\":[]}"}}]}`))
	}))
	defer upstream.Close()

	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	cfg.Templates.IssueDefault = ""
	cfg.Templates.EpicDefault = ""
	streaming := false // The test upstream returns a complete JSON response, not SSE.
	cfg.LLM = &config.LLM{Endpoint: upstream.URL, Model: "test", Streaming: &streaming}
	srv, err := New(cfg, Options{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.readModel.Load(httptest.NewRequest(http.MethodGet, "/", nil).Context()); err != nil {
		t.Fatal(err)
	}

	body := bytes.NewBufferString(`{"kind":"issue","instruction":"write tracing work"}`)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/llm/draft", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	items, err := srv.items.List("issue")
	if err != nil || len(items) != 0 {
		t.Fatalf("draft mutated portfolio: items=%d err=%v", len(items), err)
	}
}

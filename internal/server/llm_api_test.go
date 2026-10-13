package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/example/portfolio-cli/internal/config"
)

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
	cfg.LLM = &config.LLM{Endpoint: upstream.URL, Model: "test"}
	srv, err := New(cfg, Options{Listen: "127.0.0.1:0"})
	if err != nil { t.Fatal(err) }
	if _, err := srv.readModel.Load(httptest.NewRequest(http.MethodGet, "/", nil).Context()); err != nil { t.Fatal(err) }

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

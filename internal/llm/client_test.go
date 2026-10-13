package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/example/portfolio-cli/internal/config"
)

func TestNewDisabled(t *testing.T) {
	client, status := New(nil)
	if client != nil || status.Enabled || status.Available {
		t.Fatalf("unexpected disabled status: %#v", status)
	}
}

func TestGenerateRetriesServerError(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			http.Error(w, "temporary", http.StatusBadGateway)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "test-model" {
			t.Fatalf("model = %v", body["model"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"title\":\"Draft\"}"}}]}`))
	}))
	defer server.Close()

	client, status := New(&config.LLM{Endpoint: server.URL, Model: "test-model"})
	if !status.Available {
		t.Fatalf("status unavailable: %#v", status)
	}
	got, err := client.Generate(context.Background(), GenerateRequest{System: "system", User: "user"})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || got != `{"title":"Draft"}` {
		t.Fatalf("calls=%d got=%q", calls, got)
	}
}

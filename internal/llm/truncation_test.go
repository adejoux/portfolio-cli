package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/config"
)

func TestStreamingLengthIsRejected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"title\\\":\\\"unfinished\"},\"finish_reason\":\"length\"}]}\n\n"))
	}))
	defer server.Close()
	client, _ := New(&config.LLM{Endpoint: server.URL, Model: "test"})
	_, err := client.Generate(context.Background(), GenerateRequest{User: "test"})
	if err == nil || !strings.Contains(err.Error(), "finish_reason=length") {
		t.Fatalf("expected truncation error, got %v", err)
	}
}

func TestNonStreamingLengthIsRejected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"title\":\"unfinished"},"finish_reason":"length"}]}`))
	}))
	defer server.Close()
	streaming := false
	client, _ := New(&config.LLM{Endpoint: server.URL, Model: "test", Streaming: &streaming})
	_, err := client.Generate(context.Background(), GenerateRequest{User: "test"})
	if err == nil || !strings.Contains(err.Error(), "finish_reason=length") {
		t.Fatalf("expected truncation error, got %v", err)
	}
}

package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/example/portfolio-cli/internal/config"
)

func TestStreamingReasoningContentAndAnswerAreSeparated(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(
			"data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"Thinking \"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"reasoning\":\"carefully\"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"title\\\":\\\"Draft\\\"}\"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
				"data: [DONE]\n\n",
		))
	}))
	defer server.Close()

	client, _ := New(&config.LLM{Endpoint: server.URL, Model: "test"})
	var progress []Progress
	ctx := WithProgress(context.Background(), func(p Progress) { progress = append(progress, p) })
	answer, err := client.Generate(ctx, GenerateRequest{User: "write an issue"})
	if err != nil {
		t.Fatal(err)
	}
	if answer != `{"title":"Draft"}` {
		t.Fatalf("answer = %q", answer)
	}
	var sawReasoning, sawGenerating bool
	for _, p := range progress {
		if p.Stage == "reasoning" && p.Reasoning == "Thinking carefully" && p.ReasoningBytes == len("Thinking carefully") {
			sawReasoning = true
		}
		if p.Stage == "generating" && p.Text == answer {
			sawGenerating = true
		}
	}
	if !sawReasoning || !sawGenerating {
		t.Fatalf("missing reasoning/generation progress: %#v", progress)
	}
}

func TestStreamingQwenThinkTagsAcrossChunks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(
			"data: {\"choices\":[{\"delta\":{\"content\":\"<thi\"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"content\":\"nk>Consider the task\"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"content\":\" then return JSON</thi\"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"content\":\"nk>\\n{\\\"title\\\":\\\"Issue\\\"}\"}}]}\n\n" +
				"data: [DONE]\n\n",
		))
	}))
	defer server.Close()

	client, _ := New(&config.LLM{Endpoint: server.URL, Model: "qwen3"})
	var reasoning string
	ctx := WithProgress(context.Background(), func(p Progress) {
		if p.Reasoning != "" {
			reasoning = p.Reasoning
		}
	})
	answer, err := client.Generate(ctx, GenerateRequest{User: "write an issue"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(answer) != `{"title":"Issue"}` {
		t.Fatalf("think tags leaked into answer: %q", answer)
	}
	if reasoning != "Consider the task then return JSON" {
		t.Fatalf("reasoning = %q", reasoning)
	}
}

func TestStreamingUnclosedThinkBlockFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"<think>never finished\"},\"finish_reason\":\"stop\"}]}\n\n"))
	}))
	defer server.Close()
	client, _ := New(&config.LLM{Endpoint: server.URL, Model: "qwen3"})
	_, err := client.Generate(context.Background(), GenerateRequest{User: "test"})
	if err == nil || !strings.Contains(err.Error(), "not closed") {
		t.Fatalf("expected an incomplete reasoning error, got %v", err)
	}
}

func TestNonStreamingQwenThinkBlock(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"<think>Reason here</think>\\n{\\"title\\":\\"Draft\\"}"},"finish_reason":"stop"}]}`))
	}))
	defer server.Close()
	streaming := false
	client, _ := New(&config.LLM{Endpoint: server.URL, Model: "qwen3", Streaming: &streaming})
	var received string
	ctx := WithProgress(context.Background(), func(p Progress) {
		if p.Stage == "reasoning" {
			received = p.Reasoning
		}
	})
	answer, err := client.Generate(ctx, GenerateRequest{User: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(answer) != `{"title":"Draft"}` || received != "Reason here" {
		t.Fatalf("answer=%q reasoning=%q", answer, received)
	}
}

func TestReasoningTailPreservesUTF8(t *testing.T) {
	value := strings.Repeat("é", maxVisibleReasoningBytes)
	tail := reasoningTail(value)
	if len(tail) > maxVisibleReasoningBytes || !strings.HasSuffix(tail, "é") || !strings.HasPrefix(tail, "é") {
		t.Fatalf("invalid reasoning tail: %d bytes", len(tail))
	}
}

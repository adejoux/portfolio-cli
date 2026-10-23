package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/llm"
)

func TestLLMProgressStoresReasoningSeparateFromAnswer(t *testing.T) {
	events := make(chan tea.Msg, 1)
	assistant := &llmAssistantState{Busy: true, ShowReasoning: true, Events: events}
	m := Model{createForm: &createForm{Assistant: assistant}}
	next, cmd := m.Update(llmProgressMsg{progress: llm.Progress{
		Stage: "reasoning", Reasoning: "checking details", ReasoningBytes: len("checking details"),
	}})
	if cmd == nil {
		t.Fatal("progress listener was not rearmed")
	}
	updated := next.(Model).createForm.Assistant
	if updated.Reasoning != "checking details" || updated.Stage != "reasoning" || updated.Generated != "" {
		t.Fatalf("incorrect reasoning progress state: %+v", updated)
	}
	next, _ = next.(Model).Update(llmProgressMsg{progress: llm.Progress{
		Stage: "generating", Text: `{"title":"Draft"}`, Bytes: len(`{"title":"Draft"}`),
	}})
	updated = next.(Model).createForm.Assistant
	if updated.Reasoning != "checking details" || updated.Generated != `{"title":"Draft"}` {
		t.Fatalf("reasoning was lost after answer event: %+v", updated)
	}
}

func TestLLMTailPreviewShowsRecentReasoning(t *testing.T) {
	got := llmTailPreview("first line\nsecond line\nthird line", 40, 2)
	if got != "second line\nthird line" {
		t.Fatalf("tail preview = %q", got)
	}
	got = llmTailPreview("safe\x1b[31m\nlatest", 40, 2)
	if strings.Contains(got, "\x1b") || !strings.Contains(got, "latest") {
		t.Fatalf("unsafe reasoning preview: %q", got)
	}
}

func TestLLMReasoningVisibilityToggle(t *testing.T) {
	assistant := &llmAssistantState{Busy: true, ShowReasoning: true}
	m := Model{createForm: &createForm{Assistant: assistant}}
	next, _ := m.handleLLMAssistantKey(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if next.(Model).createForm.Assistant.ShowReasoning {
		t.Fatal("Ctrl+R did not hide reasoning")
	}
}

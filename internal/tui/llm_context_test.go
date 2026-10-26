package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/adejoux/portfolio-cli/internal/authoring"
)

func TestLLMAssistantShowsContextSourcesBeforeGenerating(t *testing.T) {
	assistant := &llmAssistantState{UseContext: true, ContextProject: "api"}
	m := testListModel(nil)
	m.createForm = &createForm{Assistant: assistant}

	if !strings.Contains(ansi.Strip(m.renderLLMAssistant(120, 40)), "checking AGENTS.md") {
		t.Fatal("the context line should say it is still being checked")
	}

	// A result for another project is stale and ignored.
	next, _ := m.Update(llmContextMsg{project: "web", result: authoring.ContextResult{Warnings: []string{"stale"}}})
	m = next.(Model)
	if m.createForm.Assistant.ContextChecked {
		t.Fatal("a context result for another project must be ignored")
	}

	next, _ = m.Update(llmContextMsg{project: "api", result: authoring.ContextResult{
		Documents: []authoring.ContextDocument{
			{ContextMetadata: authoring.ContextMetadata{Scope: "global", Source: "local", Path: "AGENTS.md"}},
			{ContextMetadata: authoring.ContextMetadata{Scope: "project", Source: "gitlab", Path: "Agents.md", Project: "api"}},
		},
	}})
	m = next.(Model)
	screen := ansi.Strip(m.renderLLMAssistant(140, 40))
	if !strings.Contains(screen, "global AGENTS.md (local) · project Agents.md (gitlab)") {
		t.Fatalf("sources missing:\n%s", screen)
	}
	if m.createForm.Assistant.ShowContext {
		t.Fatal("the background check must not open the full preview")
	}
}

func TestLLMAssistantExplainsMissingContext(t *testing.T) {
	for name, tc := range map[string]struct {
		result authoring.ContextResult
		want   []string
	}{
		"turned off": {authoring.ContextResult{Disabled: true}, []string{"off in configuration", "authoring.agents_context.enabled"}},
		"not found":  {authoring.ContextResult{Warnings: []string{"project api GitLab AGENTS context: AGENTS.md not found in acme/api"}}, []string{"no AGENTS.md found", "not found in acme/api"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := testListModel(nil)
			m.createForm = &createForm{Assistant: &llmAssistantState{UseContext: true, ContextProject: "api", ContextChecked: true, Context: tc.result}}
			screen := ansi.Strip(m.renderLLMAssistant(160, 40))
			for _, want := range tc.want {
				if !strings.Contains(screen, want) {
					t.Fatalf("missing %q:\n%s", want, screen)
				}
			}
		})
	}
}

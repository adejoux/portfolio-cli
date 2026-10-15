package authoring

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/llm"
)

type fakeGenerator struct{ response string }

func (f fakeGenerator) Generate(context.Context, llm.GenerateRequest) (string, error) {
	return f.response, nil
}

func TestDraftResultReportsAgentsContext(t *testing.T) {
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	cfg.Authoring.AgentsContext.Enabled = true
	if err := os.WriteFile(filepath.Join(cfg.Storage.Root, "AGENTS.md"), []byte("Use Given/When/Then acceptance criteria."), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := New(cfg, fakeGenerator{response: `{"title":"Clear title","description":"Useful body","labels":[]}`})
	result, err := svc.DraftResult(context.Background(), Request{Kind: domain.KindIssue, Instruction: "write it"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Context) != 1 || result.Context[0].Source != "global" {
		t.Fatalf("context=%#v", result.Context)
	}
}

func TestDraftFiltersInventedLabels(t *testing.T) {
	svc := New(config.Default(), fakeGenerator{response: `{"title":"Clear title","description":"## Outcome\nShip it.","labels":["Backend","invented","backend"]}`})
	proposal, err := svc.Draft(context.Background(), Request{
		Kind: domain.KindIssue, Instruction: "write it", AllowedLabels: []string{"backend", "QAP"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(proposal.Labels) != 1 || proposal.Labels[0] != "backend" {
		t.Fatalf("labels = %#v", proposal.Labels)
	}
}

func TestDraftRejectsEmptyInput(t *testing.T) {
	svc := New(config.Default(), fakeGenerator{response: `{}`})
	if _, err := svc.Draft(context.Background(), Request{Kind: domain.KindEpic}); err == nil {
		t.Fatal("expected validation error")
	}
}

package authoring

import (
	"context"
	"strings"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestDraftResultIncompleteJSONDiagnostic(t *testing.T) {
	svc := New(config.Default(), fakeGenerator{response: `{"title":"unfinished","description":"partial`})
	_, err := svc.DraftResult(context.Background(), Request{Kind: domain.KindIssue, Instruction: "write an issue"})
	if err == nil || !strings.Contains(err.Error(), "incomplete JSON") {
		t.Fatalf("expected incomplete JSON diagnostic, got %v", err)
	}
	if strings.Contains(err.Error(), "unfinished") {
		t.Fatalf("response content leaked in error: %v", err)
	}
}

package cli

import (
	"bytes"
	"strings"
	"testing"

	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

func TestPrintApplyResultListsFailedItems(t *testing.T) {
	var out bytes.Buffer
	printApplyResult(&out, portfoliosync.ApplyResult{
		Created: 1, Failed: 1,
		FailedItems: []portfoliosync.FailedItem{{
			ID: "iss_a", Kind: "issue", Title: "A", Action: portfoliosync.ActionUpdate,
			Error: "update work item: Parent is not allowed", Hint: "GitLab rejected the change; correct the item and sync again.",
			Retryable: false,
		}},
	})
	text := out.String()
	for _, want := range []string{"Failed: 1", "FAILED update issue iss_a · A", "Parent is not allowed", "How to fix:"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q:\n%s", want, text)
		}
	}
}

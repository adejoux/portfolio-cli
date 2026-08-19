package gitlab

import (
	"strings"
	"testing"
)

func TestRecentGroupIssuesOperationIsRegistered(t *testing.T) {
	op := operationDocument(OpRecentGroupIssues)
	for _, want := range []string{"issues(", "groupFullPath", "CREATED_DESC", "project", "fullPath", "pageInfo"} {
		if !strings.Contains(op, want) {
			t.Fatalf("operation missing %q: %s", want, op)
		}
	}
}

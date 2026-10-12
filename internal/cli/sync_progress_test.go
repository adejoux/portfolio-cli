package cli

import (
	"strings"
	"testing"

	portfoliosync "github.com/example/portfolio-cli/internal/sync"
)

func TestFormatSyncProgressShowsOverallAndPhaseProgress(t *testing.T) {
	line := formatSyncProgress(portfoliosync.ProgressEvent{
		Phase: portfoliosync.ProgressItems, PhaseIndex: 5, PhaseCount: 6,
		Current: 2, Total: 4, ItemTitle: "Upgrade API", Message: "Synchronizing issue",
	})
	for _, want := range []string{"75%", "2/4", "Synchronizing issue", "Upgrade API"} {
		if !strings.Contains(line, want) {
			t.Fatalf("progress %q does not contain %q", line, want)
		}
	}
}


package sync

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestRemotePlanReportsItsSteps(t *testing.T) {
	f := newApplyFixture(t)
	unchanged := f.issue(t, "iss_a", "", f.gitlab.addRemote("Issue", "A", "OPEN"))
	f.baseline(t, unchanged)
	edited := f.issue(t, "iss_b", "", f.gitlab.addRemote("Issue", "B", "OPEN"))
	f.baseline(t, edited)
	edited.Title = "B edited"
	if err := f.repo.Save(edited); err != nil {
		t.Fatal(err)
	}

	var events []ProgressEvent
	_, err := RemotePlanWithOptions(t.Context(), f.cfg, "gl", []*domain.WorkItem{unchanged, edited}, f.store, false, nil, RemotePlanOptions{
		Full:     true,
		Progress: func(event ProgressEvent) { events = append(events, event) },
	})
	if err != nil {
		t.Fatal(err)
	}

	var phases []ProgressPhase
	last := map[ProgressPhase]ProgressEvent{}
	for _, event := range events {
		if len(phases) == 0 || phases[len(phases)-1] != event.Phase {
			phases = append(phases, event.Phase)
		}
		if event.PhaseCount != planProgressPhaseCount || event.Message == "" {
			t.Fatalf("incomplete event: %+v", event)
		}
		last[event.Phase] = event
	}
	want := []ProgressPhase{ProgressPrepare, ProgressSummaries, ProgressDetails}
	if len(phases) != len(want) {
		t.Fatalf("phases = %v, want %v", phases, want)
	}
	for i := range want {
		if phases[i] != want[i] {
			t.Fatalf("phases = %v, want %v", phases, want)
		}
	}
	if got := last[ProgressSummaries]; got.Current != 2 || got.Total != 2 {
		t.Fatalf("the full scan should end with every linked item read: %+v", got)
	}
	if got := last[ProgressDetails]; got.Total == 0 || got.Current != got.Total {
		t.Fatalf("the edited item should be read in full: %+v", got)
	}
}

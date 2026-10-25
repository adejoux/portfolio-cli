package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

var syncTestStart = time.Date(2026, 10, 25, 10, 0, 0, 0, time.UTC)

func syncTestAt(ms int) time.Time { return syncTestStart.Add(time.Duration(ms) * time.Millisecond) }

func stepByPhase(t *testing.T, r *syncRun, phase portfoliosync.ProgressPhase) syncStep {
	t.Helper()
	for _, s := range r.Steps {
		if s.Phase == phase {
			return s
		}
	}
	t.Fatalf("no step %s", phase)
	return syncStep{}
}

func TestSyncRunTracksStepsAndOutcomes(t *testing.T) {
	r := newSyncRun("gitlab-main", true, syncTestAt(0))
	if len(r.Steps) != 7 || r.Steps[0].Phase != portfoliosync.ProgressCollections {
		t.Fatalf("steps = %+v", r.Steps)
	}
	if len(newSyncRun("gitlab-main", false, syncTestAt(0)).Steps) != 6 {
		t.Fatal("the collections step is only shown when collections are synchronized")
	}

	r.apply(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressCollections, Indeterminate: true}, syncTestAt(0))
	// Jumping to a later phase completes the steps before it.
	r.apply(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressItems, Current: 1, Total: 3, Outcome: portfoliosync.OutcomeCreated, ItemTitle: "A"}, syncTestAt(1000))
	r.apply(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressItems, Current: 2, Total: 3, Outcome: portfoliosync.OutcomeUnchanged, ItemTitle: "B"}, syncTestAt(1100))
	r.apply(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressItems, Current: 3, Total: 3, Outcome: portfoliosync.OutcomeFailed, ItemTitle: "C"}, syncTestAt(1200))

	if s := stepByPhase(t, r, portfoliosync.ProgressCollections); s.State != stepDone || s.Finished.Sub(s.Started) != time.Second {
		t.Fatalf("collections step = %+v", s)
	}
	if s := stepByPhase(t, r, portfoliosync.ProgressItems); s.State != stepRunning || s.Current != 3 || s.Total != 3 {
		t.Fatalf("items step = %+v", s)
	}
	if r.Tally[portfoliosync.OutcomeCreated] != 1 || r.Tally[portfoliosync.OutcomeUnchanged] != 1 || r.Tally[portfoliosync.OutcomeFailed] != 1 {
		t.Fatalf("tally = %v", r.Tally)
	}
	// Unchanged items are counted but not listed as recent activity.
	if len(r.Recent) != 2 || r.Recent[0].Title != "C" || r.Recent[1].Title != "A" {
		t.Fatalf("recent = %+v", r.Recent)
	}

	r.finish(portfoliosync.ApplyResult{}, nil, syncTestAt(1500))
	for _, s := range r.Steps {
		if s.State != stepDone {
			t.Fatalf("after success, step %s is %v", s.Label, s.State)
		}
	}
}

func TestSyncRunMarksTheRunningStepFailed(t *testing.T) {
	r := newSyncRun("gitlab-main", false, syncTestAt(0))
	r.apply(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressSummaries, Current: 10, Total: 10}, syncTestAt(100))
	r.finish(portfoliosync.ApplyResult{}, errors.New("HTTP 401"), syncTestAt(200))
	if s := stepByPhase(t, r, portfoliosync.ProgressSummaries); s.State != stepFailed {
		t.Fatalf("summaries step = %+v", s)
	}
	if s := stepByPhase(t, r, portfoliosync.ProgressItems); s.State != stepPending {
		t.Fatalf("later step = %+v", s)
	}
}

func TestSyncProgressDialogKeys(t *testing.T) {
	m := testListModel(nil)
	m.page = PageSync
	m.syncRun = newSyncRun("gitlab-main", false, time.Now())
	m.busy = true

	updated, _ := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = updated.(Model)
	if !m.syncRun.Hidden {
		t.Fatal("esc should send the running sync to the background")
	}
	if !strings.Contains(ansi.Strip(m.renderFooter(160)), "p show progress") {
		t.Fatalf("footer should offer to show the progress: %q", ansi.Strip(m.renderFooter(160)))
	}
	updated, _ = m.handleKey(tea.KeyPressMsg{Code: 'p', Text: "p"})
	m = updated.(Model)
	if m.syncRun.Hidden {
		t.Fatal("p should show the progress again")
	}

	updated, _ = m.Update(syncApplyMsg{result: portfoliosync.ApplyResult{Created: 1}})
	m = updated.(Model)
	if m.syncRun == nil || !m.syncRun.done() {
		t.Fatal("a visible run should show its summary when it ends")
	}
	updated, _ = m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if m.syncRun != nil {
		t.Fatal("enter should close the summary")
	}
}

func TestBackgroundSyncDoesNotPopUpWhenItEnds(t *testing.T) {
	m := testListModel(nil)
	m.syncRun = newSyncRun("gitlab-main", false, time.Now())
	m.syncRun.Hidden = true
	m.busy = true
	updated, _ := m.Update(syncApplyMsg{})
	if updated.(Model).syncRun != nil {
		t.Fatal("a background run should not open a dialog when it ends")
	}
}

func TestSyncProgressDialogFitsTheScreen(t *testing.T) {
	r := newSyncRun("gitlab-main", true, syncTestAt(0))
	r.apply(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressSummaries, Current: 300, Total: 300}, syncTestAt(500))
	for i := 0; i < 40; i++ {
		outcome := []portfoliosync.ItemOutcome{"created", "updated", "pulled", "blocked", "failed", "unchanged", "closed"}[i%7]
		r.apply(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressItems, Current: i + 1, Total: 400, Outcome: outcome, ItemTitle: strings.Repeat("Very long work item title ", 5)}, syncTestAt(600+i))
	}
	for _, size := range [][2]int{{60, 20}, {80, 24}, {120, 36}} {
		for _, finished := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d done=%v", size[0], size[1], finished), func(t *testing.T) {
				run := *r
				run.Steps = append([]syncStep(nil), r.Steps...)
				if finished {
					run.finish(portfoliosync.ApplyResult{Failed: 1}, errors.New(strings.Repeat("a long error message ", 10)), syncTestAt(2000))
				}
				m := testListModel([]row{{ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", State: "open"}})
				m.page = PageSync
				m.width, m.height = size[0], size[1]
				m.syncRun = &run
				out := m.render()
				lines := strings.Split(out, "\n")
				if len(lines) > size[1] {
					t.Fatalf("height %d > %d", len(lines), size[1])
				}
				for i, line := range lines {
					if w := lipgloss.Width(line); w > size[0] {
						t.Fatalf("line %d width %d > %d", i, w, size[0])
					}
				}
				plain := ansi.Strip(out)
				if !strings.Contains(plain, "Scan GitLab") {
					t.Fatalf("steps missing:\n%s", plain)
				}
			})
		}
	}
}

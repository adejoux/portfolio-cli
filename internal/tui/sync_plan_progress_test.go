package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

func TestSyncPlanRunSkipsCollectionsOfAnIncrementalPlan(t *testing.T) {
	r := newSyncPlanRun("gitlab-main", syncTestAt(0))
	if len(r.Steps) != 5 || r.Steps[0].Phase != portfoliosync.ProgressPrepare {
		t.Fatalf("steps = %+v", r.Steps)
	}
	r.apply(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressSummaries, Indeterminate: true}, syncTestAt(100))
	r.apply(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressMilestones, Message: "3 milestones, 0 to sync"}, syncTestAt(200))
	r.apply(skippedStep(portfoliosync.ProgressCollections, "checked by full plans (S)"), syncTestAt(300))
	if s := stepByPhase(t, r, portfoliosync.ProgressCollections); s.State != stepSkipped {
		t.Fatalf("collections step = %+v", s)
	}
	r.finish(portfoliosync.ApplyResult{}, nil, syncTestAt(400))
	if s := stepByPhase(t, r, portfoliosync.ProgressCollections); s.State != stepSkipped {
		t.Fatalf("finishing the run must keep the skipped step: %+v", s)
	}
	if s := stepByPhase(t, r, portfoliosync.ProgressMilestones); s.State != stepDone {
		t.Fatalf("milestones step = %+v", s)
	}
}

func TestSyncPlanDialog(t *testing.T) {
	m := testListModel(nil)
	m.busy = true
	m.syncPlanGeneration = 1
	m.syncRun = newSyncPlanRun("gitlab-main", time.Now())
	m.syncRun.apply(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressSummaries, Current: 50, Total: 120, Message: "Verifying every linked GitLab item"}, time.Now())

	screen := ansi.Strip(m.renderSyncRun(100, 30, time.Now()))
	for _, want := range []string{"Building sync plan", "Scan GitLab", "50/120", "esc run in background"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("dialog misses %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "blocked") || strings.Contains(screen, "failed") {
		t.Fatalf("a plan has no item outcomes to tally:\n%s", screen)
	}

	updated, _ := m.Update(syncPlanMsg{generation: 1})
	m = updated.(Model)
	if m.syncRun != nil || m.page != PageSync {
		t.Fatalf("a ready plan should close the dialog and show the sync view (run=%v page=%v)", m.syncRun, m.page)
	}
}

func TestSyncPlanDialogShowsTheFailedStep(t *testing.T) {
	m := testListModel(nil)
	m.busy = true
	m.syncPlanGeneration = 1
	m.syncRun = newSyncPlanRun("gitlab-main", time.Now())
	m.syncRun.apply(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressDetails, Total: 4, Message: "Reading changed items"}, time.Now())

	updated, _ := m.Update(syncPlanMsg{generation: 1, err: errors.New("detail batch: HTTP 502")})
	m = updated.(Model)
	if m.syncRun == nil || !m.syncRun.done() {
		t.Fatal("a failed plan should keep its dialog open")
	}
	if s := stepByPhase(t, m.syncRun, portfoliosync.ProgressDetails); s.State != stepFailed {
		t.Fatalf("details step = %+v", s)
	}
	screen := ansi.Strip(m.renderSyncRun(100, 30, time.Now()))
	if !strings.Contains(screen, "Sync plan failed") || !strings.Contains(screen, "HTTP 502") {
		t.Fatalf("dialog should report the failure:\n%s", screen)
	}
}

func TestSyncPlanKeepsAVisibleSyncSummary(t *testing.T) {
	m := testListModel(nil)
	summary := newSyncRun("gitlab-main", false, time.Now())
	summary.finish(portfoliosync.ApplyResult{Created: 1}, nil, time.Now())
	m.syncRun = summary
	_ = m.startSyncPlan(false)
	if m.syncRun != summary {
		t.Fatal("starting a plan must not replace a sync summary that is on screen")
	}
}

func TestStaleSyncTicksStop(t *testing.T) {
	m := testListModel(nil)
	old := newSyncPlanRun("gitlab-main", time.Now())
	m.syncRun = newSyncPlanRun("gitlab-main", time.Now())
	if _, cmd := m.Update(syncTickMsg{run: old}); cmd != nil {
		t.Fatal("ticks of a run that is no longer shown should stop")
	}
	if _, cmd := m.Update(syncTickMsg{run: m.syncRun}); cmd == nil {
		t.Fatal("ticks of the shown run should continue")
	}
}

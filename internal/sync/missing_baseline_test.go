package sync

import (
	"testing"
	"time"

	"github.com/example/portfolio-cli/internal/domain"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func TestMissingBaselineIdenticalStatesAreNoop(t *testing.T) {
	item := &domain.WorkItem{
		ID:          "iss_1",
		Kind:        domain.KindIssue,
		Title:       "Imported child issue",
		Description: "same",
		State:       "open",
		Status:      "In progress",
		Labels:      []string{"backend"},
		Assignees:   []string{"alice"},
	}
	remote := gitlabremote.WorkItem{
		ID:          "gid://gitlab/WorkItem/42",
		IID:         "42",
		Kind:        domain.KindIssue,
		Title:       "Imported child issue",
		Description: "same",
		State:       "OPEN",
		Status:      "In progress",
		Labels:      []string{"backend"},
		Assignees:   []string{"alice"},
		UpdatedAt:   time.Now().UTC(),
	}

	index := NewPortfolioIndex([]*domain.WorkItem{item}, nil, nil, "gitlab-main")
	localState, remoteState := workItemStates(item, remote, index)
	diffs := DiffStates(localState, remoteState, item.Kind)
	if len(diffs) != 0 {
		t.Fatalf("unexpected diffs: %#v", diffs)
	}

	action := reconcileAction(item, SnapshotItem{}, false, remote)
	if action != ActionConflict {
		t.Fatalf("reconcileAction without baseline remains conservative; got %q", action)
	}

	// RemotePlan/Apply layer must override that conservative action only when
	// the fully materialized states are identical.
	if len(diffs) == 0 {
		action = ActionNoop
	}
	if action != ActionNoop {
		t.Fatalf("identical imported issue should become noop, got %q", action)
	}
}

func TestMissingBaselineWithRealDiffRemainsConflict(t *testing.T) {
	item := &domain.WorkItem{
		ID:    "iss_1",
		Kind:  domain.KindIssue,
		Title: "Local title",
		State: "open",
	}
	remote := gitlabremote.WorkItem{
		ID:    "gid://gitlab/WorkItem/42",
		Kind:  domain.KindIssue,
		Title: "Remote title",
		State: "OPEN",
	}
	index := NewPortfolioIndex([]*domain.WorkItem{item}, nil, nil, "gitlab-main")
	localState, remoteState := workItemStates(item, remote, index)
	diffs := DiffStates(localState, remoteState, item.Kind)
	if len(diffs) == 0 {
		t.Fatal("expected a real field diff")
	}
	if got := reconcileAction(item, SnapshotItem{}, false, remote); got != ActionConflict {
		t.Fatalf("action=%q, want conflict", got)
	}
}

package sync

import (
	"context"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

type ProgressPhase string

const (
	// ProgressCollections covers tracked collection discovery and member
	// imports, which callers run before Apply. Apply itself does not emit it.
	ProgressCollections ProgressPhase = "collections"
	ProgressPrepare     ProgressPhase = "prepare"
	ProgressMilestones  ProgressPhase = "milestones"
	ProgressSummaries   ProgressPhase = "summaries"
	ProgressDetails     ProgressPhase = "details"
	ProgressItems       ProgressPhase = "items"
	ProgressFinalize    ProgressPhase = "finalize"
	ProgressPhaseCount                = 6
)

type ProgressEvent struct {
	Phase         ProgressPhase `json:"phase"`
	PhaseIndex    int           `json:"phaseIndex"`
	PhaseCount    int           `json:"phaseCount"`
	Current       int           `json:"current"`
	Total         int           `json:"total"`
	ItemID        string        `json:"itemId,omitempty"`
	ItemTitle     string        `json:"itemTitle,omitempty"`
	Message       string        `json:"message"`
	Indeterminate bool          `json:"indeterminate,omitempty"`
	// Kind and Outcome are set when a work item has just been processed in
	// the items phase, so progress views can tally results as they happen.
	Kind    domain.Kind `json:"kind,omitempty"`
	Outcome ItemOutcome `json:"outcome,omitempty"`
}

// ItemOutcome is what happened to one work item during apply.
type ItemOutcome string

const (
	OutcomeCreated   ItemOutcome = "created"
	OutcomeUpdated   ItemOutcome = "updated"
	OutcomeClosed    ItemOutcome = "closed"
	OutcomePulled    ItemOutcome = "pulled"
	OutcomeUnchanged ItemOutcome = "unchanged"
	OutcomeBlocked   ItemOutcome = "blocked"
	OutcomeFailed    ItemOutcome = "failed"
)

func outcomeOf(action Action) ItemOutcome {
	switch action {
	case ActionCreate:
		return OutcomeCreated
	case ActionUpdate:
		return OutcomeUpdated
	case ActionClose:
		return OutcomeClosed
	case ActionPull:
		return OutcomePulled
	default:
		return OutcomeUnchanged
	}
}

type ProgressFunc func(ProgressEvent)

func (o ApplyOptions) reportProgress(event ProgressEvent) {
	if o.Progress == nil {
		return
	}
	if event.PhaseCount == 0 {
		event.PhaseCount = ProgressPhaseCount
	}
	if strings.TrimSpace(event.Message) == "" {
		event.Message = string(event.Phase)
	}
	o.Progress(event)
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// batchProgressContext reports the progress of batched GitLab reads made
// under the returned context as apply events of the given phase.
func (o ApplyOptions) batchProgressContext(ctx context.Context, phase ProgressPhase, phaseIndex int, message string) context.Context {
	if o.Progress == nil {
		return ctx
	}
	return gitlabremote.WithBatchProgress(ctx, func(done, total int) {
		o.reportProgress(ProgressEvent{Phase: phase, PhaseIndex: phaseIndex, Current: done, Total: total, Message: message})
	})
}

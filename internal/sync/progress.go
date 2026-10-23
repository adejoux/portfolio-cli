package sync

import "strings"

type ProgressPhase string

const (
	ProgressPrepare    ProgressPhase = "prepare"
	ProgressMilestones ProgressPhase = "milestones"
	ProgressSummaries  ProgressPhase = "summaries"
	ProgressDetails    ProgressPhase = "details"
	ProgressItems      ProgressPhase = "items"
	ProgressFinalize   ProgressPhase = "finalize"
	ProgressPhaseCount               = 6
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

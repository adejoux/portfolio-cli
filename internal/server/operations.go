package server

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

type Operation struct {
	ID            string         `json:"id"`
	Kind          string         `json:"kind"`
	Status        string         `json:"status"`
	Progress      int            `json:"progress"`
	Total         int            `json:"total,omitempty"`
	Phase         string         `json:"phase,omitempty"`
	PhaseIndex    int            `json:"phaseIndex,omitempty"`
	PhaseCount    int            `json:"phaseCount,omitempty"`
	Current       int            `json:"current,omitempty"`
	PhaseTotal    int            `json:"phaseTotal,omitempty"`
	ItemID        string         `json:"itemId,omitempty"`
	ItemTitle     string         `json:"itemTitle,omitempty"`
	Indeterminate bool           `json:"indeterminate,omitempty"`
	Message       string         `json:"message,omitempty"`
	Result        any            `json:"result,omitempty"`
	Error         string         `json:"error,omitempty"`
	CreatedAt     time.Time      `json:"createdAt"`
	StartedAt     *time.Time     `json:"startedAt,omitempty"`
	FinishedAt    *time.Time     `json:"finishedAt,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
}

func (m *operationManager) syncProgress(id string, event portfoliosync.ProgressEvent) {
	m.update(id, func(op *Operation) {
		op.Phase = string(event.Phase)
		op.PhaseIndex = event.PhaseIndex
		op.PhaseCount = event.PhaseCount
		op.Progress = event.PhaseIndex - 1
		if event.Current >= event.Total && event.Total > 0 {
			op.Progress = event.PhaseIndex
		}
		op.Total = event.PhaseCount
		op.Current = event.Current
		op.PhaseTotal = event.Total
		op.ItemID = event.ItemID
		op.ItemTitle = event.ItemTitle
		op.Indeterminate = event.Indeterminate
		op.Message = event.Message
	}, "operation.progress")
}

type operationManager struct {
	mu     sync.RWMutex
	items  map[string]Operation
	order  []string
	events *eventBroker
}

func newOperationManager(events *eventBroker) *operationManager {
	return &operationManager{
		items:  make(map[string]Operation),
		events: events,
	}
}

func newOperationID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "op_" + hex.EncodeToString(b)
}

func (m *operationManager) create(kind string, total int, metadata map[string]any) Operation {
	op := Operation{
		ID: newOperationID(), Kind: kind, Status: "queued",
		Total: total, CreatedAt: time.Now().UTC(), Metadata: metadata,
	}
	m.mu.Lock()
	m.items[op.ID] = op
	m.order = append(m.order, op.ID)
	if len(m.order) > 200 {
		old := m.order[0]
		m.order = m.order[1:]
		delete(m.items, old)
	}
	m.mu.Unlock()
	m.publish("operation.queued", op)
	return op
}

func (m *operationManager) get(id string) (Operation, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	op, ok := m.items[id]
	return op, ok
}

func (m *operationManager) list() []Operation {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Operation, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- {
		if op, ok := m.items[m.order[i]]; ok {
			out = append(out, op)
		}
	}
	return out
}

func (m *operationManager) start(id, message string) {
	now := time.Now().UTC()
	m.update(id, func(op *Operation) {
		op.Status = "running"
		op.Message = message
		op.StartedAt = &now
	}, "operation.started")
}

func (m *operationManager) progress(id string, progress int, message string) {
	m.update(id, func(op *Operation) {
		op.Progress = progress
		op.Message = message
	}, "operation.progress")
}

func (m *operationManager) complete(id string, result any, message string) {
	now := time.Now().UTC()
	m.update(id, func(op *Operation) {
		op.Status = "completed"
		op.Result = result
		op.Message = message
		if op.Total > 0 {
			op.Progress = op.Total
		}
		op.FinishedAt = &now
	}, "operation.completed")
}

func (m *operationManager) fail(id string, err error) {
	now := time.Now().UTC()
	m.update(id, func(op *Operation) {
		op.Status = "failed"
		if err != nil {
			op.Error = err.Error()
			op.Message = err.Error()
		}
		op.FinishedAt = &now
	}, "operation.failed")
}

// failWithResult marks the operation failed while keeping the partial result
// of the work done before the failure.
func (m *operationManager) failWithResult(id string, err error, result any) {
	now := time.Now().UTC()
	m.update(id, func(op *Operation) {
		op.Status = "failed"
		op.Result = result
		if err != nil {
			op.Error = err.Error()
			op.Message = err.Error()
		}
		op.FinishedAt = &now
	}, "operation.failed")
}

func (m *operationManager) update(id string, mutate func(*Operation), eventType string) {
	m.mu.Lock()
	op, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	mutate(&op)
	m.items[id] = op
	m.mu.Unlock()
	m.publish(eventType, op)
}

func (m *operationManager) publish(eventType string, op Operation) {
	if m.events == nil {
		return
	}
	m.events.publish(Event{
		Type: eventType,
		Data: map[string]any{"operation": op},
	})
}

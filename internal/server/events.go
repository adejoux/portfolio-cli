package server

import (
	"encoding/json"
	"sync"
	"time"
)

type Event struct {
	Type     string         `json:"type"`
	Revision uint64         `json:"revision,omitempty"`
	Time     time.Time      `json:"time"`
	Data     map[string]any `json:"data,omitempty"`
}

type eventBroker struct {
	mu          sync.RWMutex
	subscribers map[chan Event]struct{}
}

func newEventBroker() *eventBroker {
	return &eventBroker{subscribers: make(map[chan Event]struct{})}
}

func (b *eventBroker) subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 16)
	b.mu.Lock()
	b.subscribers[ch] = struct{}{}
	b.mu.Unlock()
	cancel := func() {
		b.mu.Lock()
		if _, ok := b.subscribers[ch]; ok {
			delete(b.subscribers, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
	return ch, cancel
}

func (b *eventBroker) publish(event Event) {
	if event.Time.IsZero() {
		event.Time = time.Now().UTC()
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subscribers {
		select {
		case ch <- event:
		default:
			// Slow clients are intentionally lossy. Every event carries a
			// revision and clients refetch the authoritative projection.
		}
	}
}

func encodeSSEData(event Event) ([]byte, error) {
	return json.Marshal(event)
}

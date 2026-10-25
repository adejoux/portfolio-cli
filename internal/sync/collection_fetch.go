package sync

import (
	"context"
	gosync "sync"
)

// collectionFetchConcurrency bounds the collection reads run at once.
const collectionFetchConcurrency = 4

// collectionFetcher runs independent GitLab reads in the background and hands
// each result to the first caller that asks for it.
type collectionFetcher struct {
	ctx     context.Context
	mu      gosync.Mutex
	entries map[string]*collectionFetch
	slots   chan struct{}
	wg      gosync.WaitGroup
}

type collectionFetch struct {
	done  chan struct{}
	value any
	err   error
}

func newCollectionFetcher(ctx context.Context) *collectionFetcher {
	return &collectionFetcher{
		ctx:     ctx,
		entries: map[string]*collectionFetch{},
		slots:   make(chan struct{}, collectionFetchConcurrency),
	}
}

// start runs fetch in the background unless key is already started.
func (f *collectionFetcher) start(key string, fetch func() (any, error)) {
	f.mu.Lock()
	if _, exists := f.entries[key]; exists {
		f.mu.Unlock()
		return
	}
	entry := &collectionFetch{done: make(chan struct{})}
	f.entries[key] = entry
	f.mu.Unlock()

	f.wg.Add(1)
	go func() {
		defer f.wg.Done()
		defer close(entry.done)
		select {
		case f.slots <- struct{}{}:
		case <-f.ctx.Done():
			entry.err = f.ctx.Err()
			return
		}
		defer func() { <-f.slots }()
		entry.value, entry.err = fetch()
	}()
}

// get returns the result for key, starting fetch first when nothing started
// it, and waits for it.
func (f *collectionFetcher) get(key string, fetch func() (any, error)) (any, error) {
	f.start(key, fetch)
	f.mu.Lock()
	entry := f.entries[key]
	f.mu.Unlock()
	<-entry.done
	return entry.value, entry.err
}

// wait blocks until every started fetch has returned.
func (f *collectionFetcher) wait() { f.wg.Wait() }

// fetchAs is get with the result converted to T.
func fetchAs[T any](f *collectionFetcher, key string, fetch func() (any, error)) (T, error) {
	var zero T
	value, err := f.get(key, fetch)
	if err != nil {
		return zero, err
	}
	typed, _ := value.(T)
	return typed, nil
}

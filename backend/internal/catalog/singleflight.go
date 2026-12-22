package catalog

import (
	"context"
	"sync"
	"time"
)

type cacheItem[T any] struct {
	val       T
	expiresAt time.Time
}

type sfCall[T any] struct {
	done chan struct{}
	val  T
	err  error
}

// ttlSingleflight combines a bounded in-memory TTL cache with in-flight request deduplication.
type ttlSingleflight[T any] struct {
	mu         sync.Mutex
	maxEntries int
	entries    map[string]cacheItem[T]
	inflight   map[string]*sfCall[T]
}

func newTTLSingleflight[T any](maxEntries int) *ttlSingleflight[T] {
	if maxEntries <= 0 {
		maxEntries = 64
	}
	return &ttlSingleflight[T]{
		maxEntries: maxEntries,
		entries:    make(map[string]cacheItem[T]),
		inflight:   make(map[string]*sfCall[T]),
	}
}

func (s *ttlSingleflight[T]) Do(
	ctx context.Context,
	key string,
	useCache bool,
	ttl time.Duration,
	shouldCache func(T) bool,
	fn func(context.Context) (T, error),
) (T, bool, error) {
	var zero T
	s.mu.Lock()
	if useCache {
		if entry, ok := s.entries[key]; ok && time.Now().Before(entry.expiresAt) {
			s.mu.Unlock()
			return entry.val, true, nil
		}
	}
	if call, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		select {
		case <-call.done:
			return call.val, call.err == nil, call.err
		case <-ctx.Done():
			return zero, false, ctx.Err()
		}
	}
	call := &sfCall[T]{done: make(chan struct{})}
	s.inflight[key] = call
	s.mu.Unlock()

	val, err := fn(ctx)

	s.mu.Lock()
	if useCache && err == nil && ttl > 0 && (shouldCache == nil || shouldCache(val)) {
		if len(s.entries) >= s.maxEntries {
			clear(s.entries)
		}
		s.entries[key] = cacheItem[T]{
			val:       val,
			expiresAt: time.Now().Add(ttl),
		}
	}
	delete(s.inflight, key)
	call.val = val
	call.err = err
	close(call.done)
	s.mu.Unlock()

	return val, false, err
}

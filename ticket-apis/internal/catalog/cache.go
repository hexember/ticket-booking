package catalog

import (
	"context"
	"sync"
	"time"
)

// cache keeps values in memory for a fixed time. When many callers want the
// same missing value, one loads it and the rest wait for that answer.
type cache[K comparable, V any] struct {
	ttl  time.Duration
	load func(context.Context, K) (V, error)

	mu      sync.Mutex
	entries map[K]*entry[V]
}

type entry[V any] struct {
	done    chan struct{} // closed once value and err are set
	value   V
	err     error
	expires time.Time
}

func newCache[K comparable, V any](ttl time.Duration, load func(context.Context, K) (V, error)) *cache[K, V] {
	return &cache[K, V]{ttl: ttl, load: load, entries: map[K]*entry[V]{}}
}

func (c *cache[K, V]) get(ctx context.Context, key K) (V, error) {
	c.mu.Lock()
	e := c.entries[key]
	if e == nil || e.stale() {
		e = &entry[V]{done: make(chan struct{})}
		c.entries[key] = e
		// The load outlives a caller who gives up, because others may wait.
		go c.fill(context.WithoutCancel(ctx), key, e)
	}
	c.mu.Unlock()

	select {
	case <-e.done:
		return e.value, e.err
	case <-ctx.Done():
		var zero V
		return zero, ctx.Err()
	}
}

func (e *entry[V]) stale() bool {
	select {
	case <-e.done:
		return time.Now().After(e.expires)
	default:
		return false // still loading
	}
}

func (c *cache[K, V]) fill(ctx context.Context, key K, e *entry[V]) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	e.value, e.err = c.load(ctx, key)
	e.expires = time.Now().Add(c.ttl)

	c.mu.Lock()
	defer c.mu.Unlock()
	if e.err != nil {
		delete(c.entries, key) // never remember a failure or an unknown ID
	}
	close(e.done)
}

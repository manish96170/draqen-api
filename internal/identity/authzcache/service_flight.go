package authzcache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
)

type call[V any] struct {
	done chan struct{}
	v    V
	err  error
}

// flight runs one load per key. The leader runs fn on its own goroutine with its own context and Querier (a follower never touches the
// leader's transaction); followers wait for the result or for their own context. When the leader failed only because its own context ended,
// a live follower loads on its own instead of inheriting that error.
type flight[K comparable, V any] struct {
	mu      sync.Mutex
	calls   map[K]*call[V]
	waiting atomic.Int32 // followers currently waiting (tests wait for it)
}

func (f *flight[K, V]) do(ctx context.Context, k K, fn func() (V, error)) (v V, shared bool, err error) {
	for {
		f.mu.Lock()
		if f.calls == nil {
			f.calls = map[K]*call[V]{}
		}
		c, running := f.calls[k]
		if !running {
			c = &call[V]{done: make(chan struct{})}
			f.calls[k] = c
			f.mu.Unlock()
			f.lead(k, c, fn)
			return c.v, false, c.err
		}
		f.mu.Unlock()
		f.waiting.Add(1)
		select {
		case <-c.done:
		case <-ctx.Done():
			f.waiting.Add(-1)
			return v, true, ctx.Err()
		}
		f.waiting.Add(-1)
		if c.err != nil && (errors.Is(c.err, context.Canceled) || errors.Is(c.err, context.DeadlineExceeded)) && ctx.Err() == nil {
			continue
		}
		return c.v, true, c.err
	}
}

func (f *flight[K, V]) lead(k K, c *call[V], fn func() (V, error)) {
	defer func() {
		if r := recover(); r != nil {
			c.err = errors.New("authzcache: load panicked")
			f.finish(k, c)
			panic(r)
		}
		f.finish(k, c)
	}()
	c.v, c.err = fn()
}

func (f *flight[K, V]) finish(k K, c *call[V]) {
	f.mu.Lock()
	delete(f.calls, k)
	f.mu.Unlock()
	close(c.done)
}

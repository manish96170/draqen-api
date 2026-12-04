package settings

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// flightKey names one load: the workspace, the epoch it was read under and the invalidation fence. Loads that began before an Invalidate have an
// older fence, so a caller after it never joins them and never receives their map; different workspaces never share a flight.
type flightKey struct {
	ws    uuid.UUID
	epoch int64
	fence uint64
}

type flight struct {
	done  chan struct{}
	m     *wsMap
	start time.Time // when the leader began: the age of the map counts from here for every joiner
	err   error
}

func (c *cache) waiting() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wait
}

// load runs fn once for concurrent callers of the same flightKey. A waiter leaves when its own ctx ends; when the leader failed only because its
// own ctx ended, the waiter loads for itself instead of inheriting that error.
func (c *cache) load(ctx context.Context, k flightKey, start time.Time, fn func() (*wsMap, error)) (*wsMap, time.Time, bool, error) {
	c.mu.Lock()
	if f, ok := c.flights[k]; ok {
		c.wait++
		c.mu.Unlock()
		defer func() { c.mu.Lock(); c.wait--; c.mu.Unlock() }()
		select {
		case <-f.done:
		case <-ctx.Done():
			return nil, start, true, ctx.Err()
		}
		if f.err != nil && (errors.Is(f.err, context.Canceled) || errors.Is(f.err, context.DeadlineExceeded)) && ctx.Err() == nil {
			m, err := fn()
			return m, start, false, err
		}
		return f.m, f.start, true, f.err
	}
	f := &flight{done: make(chan struct{}), start: start}
	c.flights[k] = f
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.flights, k)
		c.mu.Unlock()
		close(f.done)
	}()
	f.m, f.err = fn()
	return f.m, start, false, f.err
}

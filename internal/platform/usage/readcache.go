package usage

import (
	"context"
	"sync"
	"time"
)

type readEntry struct {
	v     int64
	until time.Time
}

// readCache holds stored totals for ttl and is emptied by every flush; it is bounded.
type readCache struct {
	mu  sync.Mutex
	m   map[cellKey]readEntry
	max int
	ttl time.Duration
	gen uint64
}

func newReadCache(max int, ttl time.Duration) *readCache {
	return &readCache{m: map[cellKey]readEntry{}, max: max, ttl: ttl}
}

func (c *readCache) clear() {
	c.mu.Lock()
	c.m = map[cellKey]readEntry{}
	c.gen++
	c.mu.Unlock()
}

func (c *readCache) get(_ context.Context, k cellKey, now time.Time, load func() (int64, error)) (int64, error) {
	c.mu.Lock()
	e, ok := c.m[k]
	gen := c.gen
	c.mu.Unlock()
	if ok && now.Before(e.until) {
		return e.v, nil
	}
	v, err := load()
	if err != nil {
		return 0, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return v, nil // a flush ran meanwhile: do not publish a total read before it
	}
	if len(c.m) >= c.max {
		c.m = map[cellKey]readEntry{}
	}
	c.m[k] = readEntry{v, now.Add(c.ttl)}
	return v, nil
}

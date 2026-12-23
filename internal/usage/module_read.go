package usage

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

type cached struct {
	v   int64
	exp time.Time
}

// readCache holds stored totals for ReadTTL; every flush and gauge write clears it so a reader never combines a stale total with an emptied buffer.
type readCache struct {
	mu  sync.Mutex
	m   map[cellKey]cached
	max int
	ttl time.Duration
}

func newReadCache(max int, ttl time.Duration) *readCache {
	return &readCache{m: map[cellKey]cached{}, max: max, ttl: ttl}
}

func (c *readCache) clear() {
	c.mu.Lock()
	c.m = map[cellKey]cached{}
	c.mu.Unlock()
}

func (c *readCache) get(k cellKey, now time.Time, load func() (int64, error)) (int64, error) {
	c.mu.Lock()
	if x, ok := c.m[k]; ok && now.Before(x.exp) {
		c.mu.Unlock()
		return x.v, nil
	}
	c.mu.Unlock()
	v, err := load()
	if err != nil {
		return 0, err
	}
	c.mu.Lock()
	if len(c.m) < c.max {
		c.m[k] = cached{v, now.Add(c.ttl)}
	}
	c.mu.Unlock()
	return v, nil
}

// Read is the stored total (cached 30 s, dropped on every flush) plus the unflushed buffer for a counter. A storage error is returned,
// never turned into zero.
func (e *Engine) Read(ctx context.Context, ws uuid.UUID, metric, dim string) (Reading, error) {
	k, ok := e.key(ws, metric, dim, metricKinds[metric])
	if !ok {
		return Reading{}, ErrUnknownMetric
	}
	stored, err := e.reads.get(k, e.d.Clock.Now(), func() (int64, error) {
		return e.total(ctx, ws, k.periodStart(), metric, dim)
	})
	if err != nil {
		return Reading{}, err
	}
	if metricKinds[metric] {
		return Reading{Stored: stored, Value: stored}, nil
	}
	b := e.buf.peek(k)
	return Reading{Stored: stored, Buffered: b, Value: satAdd(stored, b)}, nil
}

// Check says whether add more units of the metric fit. A metric without a rule or an unlimited plan is allowed; an unreadable limit or
// total fails closed (denied, error returned). The decision counts the unflushed buffer of THIS process; other instances add up to the soft
// overshoot of RULE-8.
func (e *Engine) Check(ctx context.Context, ws uuid.UUID, metric string, add int64) (Decision, error) {
	r, ok := e.ruleFor(metric)
	if !ok {
		return Decision{}, ErrNoLimitRule
	}
	limit, limited, err := e.limitFor(ctx, ws, r)
	if err != nil {
		return Decision{Behavior: r.Behavior}, err
	}
	if !limited {
		return Decision{Allowed: true}, nil
	}
	var used int64
	for _, m := range r.Metrics {
		rd, err := e.Read(ctx, ws, m, "")
		if err != nil {
			return Decision{Behavior: r.Behavior, Limit: limit}, err
		}
		used = satAdd(used, rd.Value)
	}
	allowed := add >= 0 && satAdd(used, add) <= limit
	return Decision{Allowed: allowed || r.Behavior == BehaviorInformational, Behavior: r.Behavior, Used: used, Limit: limit}, nil
}

// total is the stored value of one cell. For a gauge the Store returns the latest row at or before the period (RULE-9: no period reset), so
// a gauge set in one month, including back to 0, reads the same in the next.
func (e *Engine) total(ctx context.Context, ws uuid.UUID, period time.Time, metric, dim string) (int64, error) {
	return e.d.Store.Total(ctx, ws, period, metric, dim)
}

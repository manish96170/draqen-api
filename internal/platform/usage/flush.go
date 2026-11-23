package usage

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Row is one usage_counters row to merge (06 13.7). Kind counter adds Value; kind gauge sets it.
type Row struct {
	Workspace uuid.UUID
	Metric    string
	Period    time.Time // first day of the month, UTC
	Dimension string
	Kind      string
	Value     int64
}

// Sink is the usage_counters store. Upsert runs ONE multi-row statement in its own transaction (rows arrive sorted by primary key,
// never together with lock-order steps 3 to 8); Total reads the stored value, Dimension "*" meaning the sum over all dimensions.
type Sink interface {
	Upsert(ctx context.Context, rows []Row) error
	Total(ctx context.Context, ws uuid.UUID, period time.Time, metric, dimension string) (int64, error)
}

// Flush writes the buffered rows. It is called at the end of every invocation, on the size and time triggers and on shutdown;
// concurrent calls queue behind each other. A failed upsert keeps every row buffered (bounded) for the next attempt.
func (m *Buffered) Flush(ctx context.Context) error {
	m.flushMu.Lock()
	defer m.flushMu.Unlock()
	rows := m.buf.drain()
	if len(rows) == 0 {
		m.th.retry(ctx)
		return nil
	}
	if err := m.d.Sink.Upsert(ctx, rows); err != nil {
		m.buf.done(false)
		m.count(ctx, "usage_flush_failed", 1)
		return err
	}
	m.buf.done(true)
	m.reads.clear()
	m.count(ctx, "usage_flush_rows", float64(len(rows)))
	m.th.evaluate(ctx, rows)
	return nil
}

func (m *Buffered) count(ctx context.Context, name string, v float64) {
	if !isNil(m.d.Metrics) {
		m.d.Metrics.Count(ctx, name, v, obs.Dim{Key: "area", Value: "usage"})
	}
}

// Start runs the size and time triggers in one goroutine; Close stops it and flushes. Start is idempotent per Buffered.
func (m *Buffered) Start() {
	m.once.Do(func() {
		t := m.d.NewTicker(m.d.FlushEvery)
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			defer t.Stop()
			for {
				select {
				case <-t.C():
				case <-m.kick:
				case <-m.stop:
					return
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				_ = m.Flush(ctx)
				cancel()
			}
		}()
	})
}

// Close stops the loop, waits for it and flushes what is left with ctx (shutdown flush).
func (m *Buffered) Close(ctx context.Context) error {
	m.closed.Store(true)
	m.stopOnce.Do(func() { close(m.stop) })
	m.wg.Wait()
	return m.Flush(ctx)
}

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

package ratelimit

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

var t0 = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

// memStore is the shared persisted side of the tests: the 06 13.8 merge on its own clock.
type memStore struct {
	mu    sync.Mutex
	clk   clock.Clock
	lvl   map[BucketKey]Merged
	rows  []UsageRow
	down  bool
	calls int
	seen  map[string]bool // applied batch ids (M04)
	// ackLost: the next write commits and then reports an error, as a dropped connection after COMMIT does.
	ackLost bool
	hang    bool // block until the caller's deadline
}

func newMem(c clock.Clock) *memStore {
	return &memStore{clk: c, lvl: map[BucketKey]Merged{}, seen: map[string]bool{}}
}

func (m *memStore) Merge(ctx context.Context, ds []Delta) ([]Merged, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if m.hang {
		m.mu.Unlock()
		<-ctx.Done()
		m.mu.Lock()
		return nil, ctx.Err()
	}
	if m.down {
		return nil, errors.New("store down")
	}
	now, out := m.clk.Now(), []Merged{}
	for _, d := range ds {
		cur := m.lvl[d.Key]
		l, at := cur.Level, now
		if !cur.At.IsZero() {
			l = math.Max(0, l-d.Capacity/3600*math.Max(0, now.Sub(cur.At).Seconds()))
			if cur.At.After(now) {
				at = cur.At
			}
		}
		if d.Batch != "" && m.seen[d.Batch+d.Key.local()] {
			d.Cost = 0
		}
		m.seen[d.Batch+d.Key.local()] = d.Batch != ""
		cur = Merged{d.Key, math.Max(0, l+d.Cost), at}
		m.lvl[d.Key] = cur
		out = append(out, cur)
	}
	if m.ackLost && len(ds) > 0 && ds[0].Batch != "" {
		m.ackLost = false
		return nil, errors.New("connection lost after commit")
	}
	return out, nil
}

func (m *memStore) AddUsage(_ context.Context, r []UsageRow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(r) > 0 && m.seen["usage"+r[0].Batch] {
		return nil
	}
	if len(r) > 0 {
		m.seen["usage"+r[0].Batch] = true
	}
	m.rows = append(m.rows, r...)
	if m.ackLost {
		m.ackLost = false
		return errors.New("connection lost after commit")
	}
	return nil
}

type counter struct {
	mu sync.Mutex
	n  map[string]int
}

func (c *counter) Count(_ context.Context, name string, v float64, _ ...obs.Dim) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n == nil {
		c.n = map[string]int{}
	}
	c.n[name] += int(v)
}
func (c *counter) Timing(context.Context, string, time.Duration, ...obs.Dim) {}
func (c *counter) get(n string) int                                          { c.mu.Lock(); defer c.mu.Unlock(); return c.n[n] }

func newEngine(t testing.TB, clk clock.Clock, st Store, mod func(*Config)) *Engine {
	t.Helper()
	c := Config{Clock: clk, Store: st, FlushAfter: 1 << 30}
	if mod != nil {
		mod(&c)
	}
	if c.Metrics == nil {
		c.Metrics = &counter{}
	}
	e, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

var (
	wsA, wsB = uuid.MustParse("00000000-0000-4000-8000-00000000000a"), uuid.MustParse("00000000-0000-4000-8000-00000000000b")
	userU    = uuid.MustParse("00000000-0000-4000-8000-000000000011")
)

func sub(ws uuid.UUID) Subject { return Subject{Kind: "user", ID: userU.String(), Workspace: ws} }

var getRoute = &router.Route{Method: "GET", Pattern: "/v1/things", OperationID: "listThings"}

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
}

func newMem(c clock.Clock) *memStore { return &memStore{clk: c, lvl: map[BucketKey]Merged{}} }

func (m *memStore) Merge(_ context.Context, ds []Delta) ([]Merged, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if m.down {
		return nil, errors.New("store down")
	}
	now, out := m.clk.Now(), []Merged{}
	for _, d := range ds {
		cur := m.lvl[d.Key]
		l := cur.Level
		if !cur.At.IsZero() {
			l = math.Max(0, l-d.Capacity/3600*now.Sub(cur.At).Seconds())
		}
		cur = Merged{d.Key, math.Max(0, l+d.Cost), now}
		m.lvl[d.Key] = cur
		out = append(out, cur)
	}
	return out, nil
}

func (m *memStore) AddUsage(_ context.Context, r []UsageRow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows = append(m.rows, r...)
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

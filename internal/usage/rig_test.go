package usage

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

var (
	ws = uuid.MustParse("00000000-0000-4000-8000-000000000001")
	t0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
)

type fakeStore struct {
	mu      sync.Mutex
	totals  map[string]int64
	applied int
	exact   int
	last    []Row // rows of the latest Apply
	err     error
}

func skey(ws uuid.UUID, p time.Time, metric, dim string) string {
	return ws.String() + "|" + p.Format("2006-01-02") + "|" + metric + "|" + dim
}

func newStore() *fakeStore { return &fakeStore{totals: map[string]int64{}} }

func (s *fakeStore) Apply(_ context.Context, rows []Row) ([]Stored, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	s.applied++
	s.last = rows
	var out []Stored
	for _, r := range rows {
		k := skey(r.Workspace, r.Period, r.Metric, r.Dimension)
		s.totals[k] += r.Value
		out = append(out, Stored{r.Workspace, r.Metric, r.Period, r.Dimension, s.totals[k], r.Limit})
	}
	return out, nil
}

func (s *fakeStore) ApplyTx(ctx context.Context, _ pgx.Tx, rows []Row) ([]Stored, error) {
	s.exact++
	return s.Apply(ctx, rows)
}

func (s *fakeStore) SetGauge(_ context.Context, _ pgx.Tx, r Row) (Stored, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.totals[skey(r.Workspace, r.Period, r.Metric, r.Dimension)] = r.Value
	return Stored{r.Workspace, r.Metric, r.Period, r.Dimension, r.Value, r.Limit}, nil
}

func (s *fakeStore) Total(_ context.Context, w uuid.UUID, p time.Time, metric, dim string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return 0, s.err
	}
	if v := s.totals[skey(w, p, metric, dim)]; v != 0 || !metricKinds[metric] {
		return v, nil
	}
	for i := 1; i <= 12 && metricKinds[metric]; i++ { // a gauge reads the latest earlier row (RULE-9)
		if v := s.totals[skey(w, p.AddDate(0, -i, 0), metric, dim)]; v != 0 {
			return v, nil
		}
	}
	return 0, nil
}

// fakeCrossings is the usage_events claim: the first Record of a unique key wins, exactly like INSERT ... ON CONFLICT DO NOTHING.
type fakeCrossings struct {
	mu      sync.Mutex
	rows    map[string]Crossing
	emitted []Crossing
	err     error
}

func newCrossings() *fakeCrossings { return &fakeCrossings{rows: map[string]Crossing{}} }

func (f *fakeCrossings) Record(_ context.Context, _ pgx.Tx, c Crossing) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return false, f.err
	}
	k := c.Workspace.String() + "|" + c.Key + "|" + c.Period.Format("2006-01-02") + "|" + c.Kind
	if _, dup := f.rows[k]; dup {
		return false, nil
	}
	f.rows[k] = c
	f.emitted = append(f.emitted, c)
	return true, nil
}

func (f *fakeCrossings) Reached(_ context.Context, period time.Time) ([]Crossing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Crossing
	for _, c := range f.rows {
		if c.Kind == KindLimitReached && c.Period.Equal(period) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeCrossings) kinds() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := map[string]int{}
	for _, c := range f.emitted {
		m[c.Kind]++
	}
	return m
}

type rig struct {
	e   *Engine
	st  *fakeStore
	cr  *fakeCrossings
	lim *fakeLimits
	clk *clock.FakeClock
	res *resumer
}

func newRig(t testing.TB, cfg Config) *rig {
	t.Helper()
	r := &rig{st: newStore(), cr: newCrossings(), lim: &fakeLimits{v: map[string]entitlements.Limit{}}, clk: clock.Fake(t0), res: &resumer{}}
	e, err := New(Deps{Store: r.st, Crossings: r.cr, Limits: r.lim, Clock: r.clk, Resumer: r.res, Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	r.e = e
	return r
}

func TestNewRequiresDeps(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("want error for empty deps")
	}
	var st *fakeStore
	if _, err := New(Deps{Store: st, Crossings: newCrossings(), Limits: &fakeLimits{}, Clock: clock.Fake(t0)}); err == nil {
		t.Fatal("typed nil Store must be refused")
	}
}

var errBoom = errors.New("boom")

package usage_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

var (
	ws  = uuid.MustParse("00000000-0000-4000-8000-000000000001")
	ws2 = uuid.MustParse("00000000-0000-4000-8000-000000000002")
	t0  = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
)

type sink struct {
	mu       sync.Mutex
	totals   map[string]int64
	batches  [][]usage.Row
	err      error
	totalErr error
	gate     chan struct{} // when set, Upsert waits for it
	called   chan struct{}
}

func newSink() *sink { return &sink{totals: map[string]int64{}, called: make(chan struct{}, 100)} }

func (s *sink) Upsert(_ context.Context, rows []usage.Row) error {
	if s.gate != nil {
		<-s.gate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.batches = append(s.batches, append([]usage.Row(nil), rows...))
	for _, r := range rows {
		k := r.Workspace.String() + r.Metric + r.Dimension + r.Period.Format("2006-01")
		if r.Kind == "gauge" {
			s.totals[k] = r.Value
		} else {
			s.totals[k] += r.Value
		}
	}
	s.called <- struct{}{}
	return nil
}

func (s *sink) Total(_ context.Context, w uuid.UUID, p time.Time, metric, dim string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.totalErr != nil {
		return 0, s.totalErr
	}
	if dim == "*" {
		dim = ""
	}
	return s.totals[w.String()+metric+dim+p.Format("2006-01")], nil
}

func (s *sink) batchCount() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.batches) }

type limits struct {
	entitlements.Service
	n map[string]int64
}

func (l limits) Limit(_ context.Context, _ uuid.UUID, k string) (int64, bool) {
	n, ok := l.n[k]
	return n, ok
}

type notifier struct {
	mu    sync.Mutex
	store map[string]bool // usage_events unique key
	sent  []usage.Crossing
	fail  int
}

func (n *notifier) Crossed(_ context.Context, c usage.Crossing) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.fail > 0 {
		n.fail--
		return errors.New("store down")
	}
	k := c.Workspace.String() + c.Resource + c.Period.String() + c.Kind
	if n.store == nil {
		n.store = map[string]bool{}
	}
	if !n.store[k] {
		n.store[k] = true
		n.sent = append(n.sent, c)
	}
	return nil
}

type ticker struct{ c chan time.Time }

func (t *ticker) C() <-chan time.Time { return t.c }
func (t *ticker) Stop()               {}

type rig struct {
	m   *usage.Buffered
	s   *sink
	n   *notifier
	clk *clock.FakeClock
	tk  *ticker
}

func newRig(t *testing.T, mut func(*usage.Deps)) *rig {
	t.Helper()
	r := &rig{s: newSink(), n: &notifier{}, clk: clock.Fake(t0), tk: &ticker{make(chan time.Time)}}
	d := usage.Deps{Sink: r.s, Clock: r.clk, Notify: r.n, NewTicker: func(time.Duration) usage.Ticker { return r.tk },
		Limits: limits{n: map[string]int64{"rules.runs_per_month": 100}}}
	if mut != nil {
		mut(&d)
	}
	m, err := usage.New(d)
	if err != nil {
		t.Fatal(err)
	}
	r.m = m
	return r
}

func (r *rig) waitFlush(t *testing.T) {
	t.Helper()
	select {
	case <-r.s.called:
	case <-time.After(5 * time.Second):
		t.Fatal("no flush")
	}
}

func a2() *clock.FakeClock { return clock.Fake(t0) }

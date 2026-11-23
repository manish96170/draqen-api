package entitlements_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

var ws = uuid.MustParse("00000000-0000-4000-8000-000000000001")

func raw(s string) json.RawMessage { return json.RawMessage(s) }

type src struct {
	mu    sync.Mutex
	snap  entitlements.Snapshot
	err   error
	loads atomic.Int64
	hook  func()
}

func (s *src) Load(context.Context, uuid.UUID) (entitlements.Snapshot, error) {
	s.loads.Add(1)
	s.mu.Lock()
	snap, err := s.snap, s.err
	s.mu.Unlock()
	if s.hook != nil {
		s.hook()
	}
	return snap, err
}

func (s *src) set(f func(*entitlements.Snapshot)) {
	s.mu.Lock()
	f(&s.snap)
	s.mu.Unlock()
}

type epochs struct {
	n   atomic.Int64
	err atomic.Bool
}

func (e *epochs) Epoch(context.Context, uuid.UUID) (int64, error) {
	if e.err.Load() {
		return 0, errors.New("epoch store down")
	}
	return e.n.Load(), nil
}

var t0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

func features() []entitlements.Feature {
	return []entitlements.Feature{
		{Key: "rules", Kind: "boolean", Default: raw("false"), Aliases: []string{"automation"}},
		{Key: "custom_roles", Kind: "boolean", Default: raw("false"), Aliases: []string{"roles.custom"}},
		{Key: "members.max", Kind: "limit", Default: raw("0")},
		{Key: "rules.runs_per_month", Kind: "quota", Default: raw("0")},
		{Key: "support.level", Kind: "enum", Default: raw(`"community"`)},
	}
}

func newEngine(t *testing.T, mut func(*entitlements.Snapshot)) (*entitlements.Engine, *src, *epochs, *clock.FakeClock) {
	t.Helper()
	s := &src{snap: entitlements.Snapshot{PlanKey: "pro", Features: features()}}
	if mut != nil {
		mut(&s.snap)
	}
	ep, clk := &epochs{}, clock.Fake(t0)
	e, err := entitlements.New(entitlements.Deps{Source: s, Epochs: ep, Clock: clk, Jitter: func(uuid.UUID) float64 { return 0.5 }})
	if err != nil {
		t.Fatal(err)
	}
	return e, s, ep, clk
}

func a2clock() *clock.FakeClock { return clock.Fake(t0) }

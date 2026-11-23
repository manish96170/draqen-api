package flags_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var t0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

type src struct {
	mu    sync.Mutex
	rows  []flags.Flag
	err   error
	loads atomic.Int64
	hook  func()
}

func (s *src) Load(context.Context, uuid.UUID) ([]flags.Flag, error) {
	s.loads.Add(1)
	s.mu.Lock()
	rows, err := append([]flags.Flag(nil), s.rows...), s.err
	s.mu.Unlock()
	if s.hook != nil {
		s.hook()
	}
	return rows, err
}

func (s *src) set(r ...flags.Flag) { s.mu.Lock(); s.rows = r; s.mu.Unlock() }

func setup(t *testing.T, rows ...flags.Flag) (*flags.Engine, *src, *clock.FakeClock) {
	t.Helper()
	s, clk := &src{rows: rows}, clock.Fake(t0)
	e, err := flags.New(flags.Deps{Source: s, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	return e, s, clk
}

func as(ws, user uuid.UUID) context.Context {
	return reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: ws, UserID: user})
}

func TestEnabledResolution(t *testing.T) {
	on := func(k string, w uuid.UUID, pct int) flags.Flag {
		return flags.Flag{Key: k, Workspace: w, Enabled: true, Rollout: pct}
	}
	w1 := id(1)
	cases := []struct {
		name string
		rows []flags.Flag
		ctx  context.Context
		want bool
	}{
		{"unknown flag", nil, as(w1, id(9)), false},
		{"instance default on", []flags.Flag{on("k", uuid.Nil, 100)}, as(w1, id(9)), true},
		{"disabled row", []flags.Flag{{Key: "k", Enabled: false, Rollout: 100}}, as(w1, id(9)), false},
		{"workspace row off beats instance on", []flags.Flag{on("k", uuid.Nil, 100), {Key: "k", Workspace: w1, Rollout: 100}}, as(w1, id(9)), false},
		{"workspace row on beats instance off", []flags.Flag{{Key: "k", Rollout: 100}, on("k", w1, 100)}, as(w1, id(9)), true},
		{"other workspace row ignored", []flags.Flag{on("k", id(2), 100)}, as(w1, id(9)), false},
		{"rollout 0", []flags.Flag{on("k", uuid.Nil, 0)}, as(w1, id(9)), false},
		{"rollout above 100 is invalid", []flags.Flag{on("k", uuid.Nil, 101)}, as(w1, id(9)), false},
		{"rollout negative is invalid", []flags.Flag{on("k", uuid.Nil, -1)}, as(w1, id(9)), false},
		{"partial rollout without subject", []flags.Flag{on("k", uuid.Nil, 99)}, context.Background(), false},
		{"full rollout without actor", []flags.Flag{on("k", uuid.Nil, 100)}, context.Background(), true},
		{"duplicate rows fail closed", []flags.Flag{on("k", uuid.Nil, 100), on("k", uuid.Nil, 100)}, as(w1, id(9)), false},
		{"bucket 21 inside 22", []flags.Flag{on("f21.sync_two_way", uuid.Nil, 22)}, as(id(1), id(9)), true},
		{"bucket 21 outside 21", []flags.Flag{on("f21.sync_two_way", uuid.Nil, 21)}, as(id(1), id(9)), false},
		{"user subject without workspace", []flags.Flag{on("f21.sync_two_way", uuid.Nil, 22)}, as(uuid.Nil, id(1)), true},
	}
	for _, c := range cases {
		key := "k"
		if len(c.rows) > 0 {
			key = c.rows[0].Key
		}
		e, _, _ := setup(t, c.rows...)
		if got := e.Enabled(c.ctx, key); got != c.want {
			t.Errorf("%s: %v want %v", c.name, got, c.want)
		}
	}
}

func TestExpiredFlagKeepsLastValue(t *testing.T) {
	past := t0.Add(-time.Hour)
	e, _, _ := setup(t, flags.Flag{Key: "k", Enabled: true, Rollout: 100, ExpiresAt: &past})
	if !e.Enabled(context.Background(), "k") {
		t.Fatal("expired flags evaluate to their last value (the lint reports them)")
	}
}

func TestCacheTTLInvalidateAndFence(t *testing.T) {
	e, s, clk := setup(t, flags.Flag{Key: "k", Enabled: true, Rollout: 100})
	ctx := context.Background()
	e.Enabled(ctx, "k")
	s.set()
	if !e.Enabled(ctx, "k") || s.loads.Load() != 1 {
		t.Fatal("must serve from cache inside the TTL")
	}
	clk.Advance(30 * time.Second)
	if e.Enabled(ctx, "k") {
		t.Fatal("must reload after 30 s")
	}
	s.set(flags.Flag{Key: "k", Enabled: true, Rollout: 100})
	e.Invalidate(uuid.Nil)
	if !e.Enabled(ctx, "k") {
		t.Fatal("Invalidate must force a reload")
	}
	s.hook = func() { e.Invalidate(uuid.Nil) }
	e.Invalidate(uuid.Nil)
	e.Enabled(ctx, "k")
	s.hook = nil
	s.set()
	if e.Enabled(ctx, "k") {
		t.Fatal("a load that started before Invalidate was published")
	}
}

func TestLoadErrorIsOffAndNotCached(t *testing.T) {
	e, s, _ := setup(t, flags.Flag{Key: "k", Enabled: true, Rollout: 100})
	s.err = errors.New("down")
	if e.Enabled(context.Background(), "k") {
		t.Fatal("source error must be off")
	}
	if _, err := e.Variant(context.Background(), "k", new(int)); err == nil {
		t.Fatal("Variant must surface the load error")
	}
	s.err = nil
	if !e.Enabled(context.Background(), "k") {
		t.Fatal("a failed load must not be cached")
	}
}

func TestConcurrentUseAndNewDeps(t *testing.T) {
	e, _, _ := setup(t, flags.Flag{Key: "k", Enabled: true, Rollout: 50})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				e.Enabled(as(id(i), id(j)), "k")
				if j%40 == 0 {
					e.Invalidate(id(i))
				}
			}
		}(i)
	}
	wg.Wait()
	var nilSrc *src
	if _, err := flags.New(flags.Deps{Source: nilSrc, Clock: clock.Fake(t0)}); err == nil {
		t.Fatal("typed-nil Source must be refused")
	}
}

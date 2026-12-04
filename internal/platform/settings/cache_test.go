package settings

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func cacheRig(t *testing.T, mod func(*Deps)) (*Engine, *fakeQ, context.Context, func(time.Duration)) {
	t.Helper()
	q := &fakeQ{rows: map[uuid.UUID][]fakeRow{wsA: {fr(ScopeWorkspace, wsA, "comments.allow_threads", `false`, false)}}}
	e, clk := newEngine(t, mustReg(t, ex), mod)
	return e, q, ctxFor(wsA, q, false), clk.Advance
}

// One query loads every key of the workspace; the map serves each later read (acceptance: one-query cache).
func TestOneQueryServesEveryKey(t *testing.T) {
	e, q, ctx, _ := cacheRig(t, nil)
	for _, def := range e.reg.All() {
		if _, err := e.Resolve(ctx, q, wsA, def.Key, Context{}); err != nil {
			t.Fatal(err)
		}
	}
	if n := q.count(); n != 1 {
		t.Fatalf("queries = %d, want 1 for %d keys", n, len(e.reg.All()))
	}
	if q.calls[0] != loadSQL {
		t.Fatal("the load must be the one workspace-keyed statement")
	}
}

func TestEveryLoadNamesTheWorkspace(t *testing.T) {
	for _, s := range []string{loadSQL, loadUserSQL, selectRowSQL, updateRowSQL, deleteRowSQL, setLockSQL, ignoredSQL, lockedAboveSQL, deleteScopeSQL} {
		if !strings.Contains(s, "workspace_id = $1") {
			t.Errorf("statement without the workspace key: %s", s)
		}
	}
}

// The entry lives for TTL and not a second longer (boundary second, item 64); an epoch change drops it at once.
func TestCacheTTLBoundaryAndEpoch(t *testing.T) {
	ep := NewLocalEpochs()
	e, q, ctx, adv := cacheRig(t, func(d *Deps) { d.TTL = 30 * time.Second; d.Epoch, d.Bump = ep.Epoch, ep.Bump })
	get := func() { _, err := e.Resolve(ctx, q, wsA, "comments.allow_threads", Context{}); must(t, err) }
	get()
	adv(30*time.Second - time.Nanosecond)
	get()
	if q.count() != 1 {
		t.Fatalf("still valid one tick before expiry, queries=%d", q.count())
	}
	adv(time.Nanosecond)
	get()
	if q.count() != 2 {
		t.Fatalf("expired exactly at TTL, queries=%d", q.count())
	}
	ep.mu.Lock()
	ep.m[wsA]++
	ep.mu.Unlock()
	get()
	if q.count() != 3 {
		t.Fatalf("a new epoch must reload, queries=%d", q.count())
	}
}

func TestTTLIsCappedAt60Seconds(t *testing.T) {
	_, err := New(Deps{Registry: mustReg(t, ex), Clock: nil})
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("clock is required: %v", err)
	}
	for _, ttl := range []time.Duration{61 * time.Second, -1} {
		if _, err := New(Deps{Registry: mustReg(t, ex), Clock: newClock(), TTL: ttl}); !errors.Is(err, ErrNotConfigured) {
			t.Fatalf("TTL %s must be refused: %v", ttl, err)
		}
	}
	if _, err := New(Deps{Registry: mustReg(t, ex), Clock: newClock(), TTL: MaxTTL}); err != nil {
		t.Fatalf("exactly 60 s is allowed: %v", err)
	}
}

// Item 59: a transaction that can write never reads or fills the shared cache (its own changes are uncommitted).
func TestWritingTransactionBypassesTheCache(t *testing.T) {
	e, q, rctx, _ := cacheRig(t, nil)
	wctx := ctxFor(wsA, q, true)
	for range 3 {
		_, err := e.Resolve(wctx, q, wsA, "comments.allow_threads", Context{})
		must(t, err)
	}
	if q.count() != 3 {
		t.Fatalf("a writing tx reads fresh every time, queries=%d", q.count())
	}
	if _, err := e.Resolve(rctx, q, wsA, "comments.allow_threads", Context{}); err != nil || q.count() != 4 {
		t.Fatalf("the writing tx must not have filled the cache: queries=%d err=%v", q.count(), err)
	}
	if _, err := e.Resolve(rctx, q, wsA, "comments.allow_threads", Context{}); err != nil || q.count() != 4 {
		t.Fatal("a read-only tx fills and then uses the cache")
	}
}

// A load that began before Invalidate cannot publish its (stale) map.
func TestInvalidateFencesAnInFlightLoad(t *testing.T) {
	e, q, ctx, _ := cacheRig(t, nil)
	var once sync.Once
	q.hook = func() { once.Do(func() { e.Invalidate(wsA) }) }
	_, err := e.Resolve(ctx, q, wsA, "comments.allow_threads", Context{})
	must(t, err)
	_, err = e.Resolve(ctx, q, wsA, "comments.allow_threads", Context{})
	must(t, err)
	if q.count() != 2 {
		t.Fatalf("the fenced load must not be cached, queries=%d", q.count())
	}
}

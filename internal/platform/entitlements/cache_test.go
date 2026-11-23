package entitlements_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

func grant(s *entitlements.Snapshot)  { s.Plan = map[string]json.RawMessage{"rules": raw("true")} }
func revoke(s *entitlements.Snapshot) { s.Plan = map[string]json.RawMessage{"rules": raw("false")} }

func TestCacheServesUntilEpochBump(t *testing.T) {
	e, s, ep, _ := newEngine(t, grant)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if !e.Has(ctx, ws, "rules") {
			t.Fatal("want granted")
		}
	}
	if s.loads.Load() != 1 {
		t.Fatalf("loads = %d, want 1", s.loads.Load())
	}
	s.set(revoke)
	if !e.Has(ctx, ws, "rules") {
		t.Fatal("cache should still answer before the epoch bump")
	}
	ep.n.Add(1)
	if e.Has(ctx, ws, "rules") {
		t.Fatal("revocation must be visible on the next read after the epoch bump")
	}
}

func TestCacheBoundedByTTLCap(t *testing.T) {
	e, s, _, clk := newEngine(t, grant)
	ctx := context.Background()
	e.Has(ctx, ws, "rules")
	clk.Advance(entitlements.MaxTTL)
	s.set(revoke)
	if e.Has(ctx, ws, "rules") {
		t.Fatal("entry older than the 60 s cap must be reloaded")
	}
}

func TestInvalidateDropsEntry(t *testing.T) {
	e, s, _, _ := newEngine(t, grant)
	ctx := context.Background()
	e.Has(ctx, ws, "rules")
	s.set(revoke)
	e.Invalidate(ws)
	if e.Has(ctx, ws, "rules") {
		t.Fatal("Invalidate must force a reload")
	}
}

func TestLoadStartedBeforeInvalidateCannotPublish(t *testing.T) {
	e, s, _, _ := newEngine(t, grant)
	ctx := context.Background()
	s.hook = func() { e.Invalidate(ws) }
	if !e.Has(ctx, ws, "rules") {
		t.Fatal("the in-flight load still answers its own caller")
	}
	s.hook = nil
	s.set(revoke)
	if e.Has(ctx, ws, "rules") {
		t.Fatal("a stale in-flight load was published after Invalidate")
	}
}

func TestSourceAndEpochErrorsDenyAndAreNotCached(t *testing.T) {
	e, s, ep, _ := newEngine(t, grant)
	ctx := context.Background()
	s.err = context.DeadlineExceeded
	if e.Has(ctx, ws, "rules") || e.Check(ctx, ws, "rules") == nil {
		t.Fatal("source error must deny")
	}
	s.err = nil
	if !e.Has(ctx, ws, "rules") {
		t.Fatal("a failed load must not be cached")
	}
	ep.err.Store(true)
	if e.Has(ctx, ws, "rules") {
		t.Fatal("epoch error must deny even with a warm cache")
	}
}

func TestOverrideExpiryEvaluatedAtReadTime(t *testing.T) {
	exp := t0.Add(10 * time.Second)
	e, _, _, clk := newEngine(t, func(s *entitlements.Snapshot) {
		s.Overrides = []entitlements.Override{{Key: "rules", Value: raw("true"), ExpiresAt: &exp}}
	})
	if !e.Has(context.Background(), ws, "rules") {
		t.Fatal("override active")
	}
	clk.Advance(11 * time.Second)
	if e.Has(context.Background(), ws, "rules") {
		t.Fatal("expired override must stop applying although the snapshot is cached")
	}
}

func TestSecondInstanceSharesEpoch(t *testing.T) {
	a, s, ep, _ := newEngine(t, grant)
	b, err := entitlements.New(entitlements.Deps{Source: s, Epochs: ep, Clock: a2clock(), Jitter: func(uuid.UUID) float64 { return 0.5 }})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a.Has(ctx, ws, "rules")
	b.Has(ctx, ws, "rules")
	s.set(revoke)
	ep.n.Add(1)
	if a.Has(ctx, ws, "rules") || b.Has(ctx, ws, "rules") {
		t.Fatal("both instances must see the bump")
	}
}

func TestConcurrentUse(t *testing.T) {
	e, _, ep, _ := newEngine(t, grant)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				e.Has(context.Background(), ws, "rules")
				if j%50 == 0 {
					e.Invalidate(ws)
					ep.n.Add(1)
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestNewRequiresDeps(t *testing.T) {
	var nilSrc *src
	if _, err := entitlements.New(entitlements.Deps{Source: nilSrc, Epochs: &epochs{}, Clock: a2clock()}); err == nil {
		t.Fatal("typed-nil Source must be refused")
	}
	if _, err := entitlements.New(entitlements.Deps{}); err == nil {
		t.Fatal("empty Deps must be refused")
	}
}

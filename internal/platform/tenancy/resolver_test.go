package tenancy

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

var ctx = context.Background()

func TestResolveCachesByIDAndSlugUntilTTL(t *testing.T) {
	r, st, clk := newRig(t)
	p := placement("acme", StatusActive, 3)
	st.put(p)
	for range 3 {
		if got, err := r.Resolve(ctx, p.WorkspaceID); err != nil || got.Epoch != 3 {
			t.Fatal(got, err)
		}
	}
	if got, err := r.BySlug(ctx, " ACME "); err != nil || got.WorkspaceID != p.WorkspaceID || st.bySlug.Load() != 0 {
		t.Fatal("slug lookup must hit the cache filled by id", got, err, st.bySlug.Load())
	}
	if st.byID.Load() != 1 {
		t.Fatal("one fetch expected", st.byID.Load())
	}
	clk.Advance(31 * time.Second)
	st.put(placement2(p, 4))
	if got, _ := r.Resolve(ctx, p.WorkspaceID); got.Epoch != 4 || st.byID.Load() != 2 {
		t.Fatal("expired entry must be refetched", got.Epoch)
	}
}

func placement2(p Placement, epoch int64) Placement { p.Epoch = epoch; return p }

func TestJitterSpreadsExpiry(t *testing.T) {
	r, st, clk := newRig(t)
	r.o.Jitter = func() float64 { return 0 }
	p := placement("early", StatusActive, 1)
	st.put(p)
	_, _ = r.Resolve(ctx, p.WorkspaceID)
	clk.Advance(24*time.Second + time.Second)
	_, _ = r.Resolve(ctx, p.WorkspaceID)
	if st.byID.Load() != 2 {
		t.Fatal("jitter 0 must expire at 0.8 * TTL = 24 s")
	}
}

func TestSingleflightCollapsesConcurrentMisses(t *testing.T) {
	r, st, _ := newRig(t)
	p := placement("busy", StatusActive, 1)
	st.put(p)
	st.gate = make(chan struct{})
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = r.Resolve(ctx, p.WorkspaceID) }()
	}
	for st.byID.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	close(st.gate)
	wg.Wait()
	if n := st.byID.Load(); n > 2 {
		t.Fatal("expected the misses to share fetches, got", n)
	}
}

func TestNegativeCacheLastsFiveSecondsAndFailsClosed(t *testing.T) {
	r, st, clk := newRig(t)
	ghost := uuid.New()
	for range 5 {
		if _, err := r.Resolve(ctx, ghost); !errors.Is(err, ErrUnknownTenant) {
			t.Fatal(err)
		}
	}
	if st.byID.Load() != 1 {
		t.Fatal("negative cache must absorb repeats", st.byID.Load())
	}
	st.put(Placement{WorkspaceID: ghost, Slug: "ghost", Status: StatusActive, Epoch: 1})
	clk.Advance(5 * time.Second)
	if _, err := r.Resolve(ctx, ghost); err != nil {
		t.Fatal("after 5 s the tenant is visible", err)
	}
}

func TestInvalidateRespectsEpoch(t *testing.T) {
	r, st, _ := newRig(t)
	p := placement("mv", StatusActive, 5)
	st.put(p)
	_, _ = r.Resolve(ctx, p.WorkspaceID)
	r.Invalidate(p.WorkspaceID, 5)
	_, _ = r.Resolve(ctx, p.WorkspaceID)
	if st.byID.Load() != 1 {
		t.Fatal("cached epoch 5 is not older than 5")
	}
	st.put(placement2(p, 6))
	if got, _ := r.ResolveAtLeast(ctx, p.WorkspaceID, 6); got.Epoch != 6 || st.byID.Load() != 2 {
		t.Fatal("a higher epoch must trigger a refetch", got.Epoch)
	}
	r.Invalidate(p.WorkspaceID, 0)
	_, _ = r.Resolve(ctx, p.WorkspaceID)
	if st.byID.Load() != 3 {
		t.Fatal("epoch 0 drops unconditionally")
	}
}

func TestLimitsRefreshEvery15SecondsWithoutRefetchingThePlacement(t *testing.T) {
	r, st, clk := newRig(t)
	p := placement("lim", StatusActive, 1)
	st.put(p)
	_, _ = r.Resolve(ctx, p.WorkspaceID)
	p.Limits.RPS = 99
	st.put(p)
	clk.Advance(16 * time.Second)
	got, _ := r.Resolve(ctx, p.WorkspaceID)
	if got.Limits.RPS != 99 || st.limitCalls.Load() != 1 || st.byID.Load() != 1 {
		t.Fatal(got.Limits.RPS, st.limitCalls.Load(), st.byID.Load())
	}
	got.Limits.KillSwitches["ai"] = false
	if again, _ := r.Resolve(ctx, p.WorkspaceID); !again.Limits.KillSwitches["ai"] {
		t.Fatal("callers must not alias the cached kill-switch map")
	}
}

func TestResolveAtLeastNeverReturnsAJoinedPreBumpFetch(t *testing.T) {
	r, st, _ := newRig(t)
	p := placement("race", StatusActive, 1)
	st.put(p)
	st.gate = make(chan struct{})
	first := make(chan Placement, 1)
	go func() { got, _ := r.Resolve(ctx, p.WorkspaceID); first <- got }()
	for st.byID.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	st.put(placement2(p, 2))
	res := make(chan Placement, 1)
	go func() { got, _ := r.ResolveAtLeast(ctx, p.WorkspaceID, 2); res <- got }()
	time.Sleep(50 * time.Millisecond)
	close(st.gate)
	<-first
	if got := <-res; got.Epoch < 2 {
		t.Fatal("ResolveAtLeast(2) returned epoch", got.Epoch)
	}
	if got, _ := r.Resolve(ctx, p.WorkspaceID); got.Epoch < 2 {
		t.Fatal("the pre-bump row was cached with a fresh TTL")
	}
}

func TestDropKeepsASlugIndexThatPointsAtAnotherWorkspace(t *testing.T) {
	c := newCache(10)
	a, b := uuid.New(), uuid.New()
	c.byID[a] = &entry{p: Placement{WorkspaceID: a, Slug: "x"}}
	c.bySlug["x"] = b
	c.dropLocked(a)
	if c.bySlug["x"] != b {
		t.Fatal("dropping a must not unindex b's slug")
	}
}

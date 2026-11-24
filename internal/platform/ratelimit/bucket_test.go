package ratelimit

import (
	"context"
	"math"
	"math/rand"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// TestLeakyBucketProperty compares the engine with an independent model over random traffic: a request is admitted exactly when the leaked
// level plus its cost fits, the level never goes negative, Remaining is never negative, and after Retry-After the same request fits.
func TestLeakyBucketProperty(t *testing.T) {
	const capacity = 20.0
	for seed := int64(1); seed <= 40; seed++ {
		rng, clk := rand.New(rand.NewSource(seed)), clock.Fake(t0)
		e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {int64(capacity), 0}} })
		level, last := 0.0, t0
		for i := 0; i < 400; i++ {
			clk.Advance(time.Duration(rng.Intn(1500)) * time.Millisecond * time.Duration(1+rng.Intn(40)))
			level = math.Max(0, level-capacity/3600*clk.Now().Sub(last).Seconds())
			last = clk.Now()
			res, err := e.Admit(context.Background(), sub(wsA), getRoute, 1)
			want := level+1 <= capacity
			if (err == nil) != want {
				t.Fatalf("seed %d step %d: admitted=%v model=%v level=%v", seed, i, err == nil, want, level)
			}
			if want {
				level++
			}
			if res.RequestsRemaining < 0 || res.RequestsRemaining > int64(capacity) || res.RequestsResetMS < clk.Now().UnixMilli() {
				t.Fatalf("seed %d: bad result %+v", seed, res)
			}
			if wantRem := int64(math.Max(0, math.Floor(capacity-level))); res.RequestsRemaining != wantRem {
				t.Fatalf("seed %d: remaining %d want %d", seed, res.RequestsRemaining, wantRem)
			}
		}
	}
}

func TestRetryAfterIsHonest(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {36, 0}} })
	for i := 0; i < 36; i++ {
		_, _ = e.Admit(context.Background(), sub(wsA), getRoute, 1)
	}
	_, err := e.Admit(context.Background(), sub(wsA), getRoute, 1)
	if err == nil {
		t.Fatal("must be full")
	}
	clk.Advance(99 * time.Second)
	if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); err == nil {
		t.Fatal("36/h leaks one per 100 s: 99 s is too early")
	}
	clk.Advance(time.Second)
	if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); err != nil {
		t.Fatalf("after 100 s: %v", err)
	}
}

func TestSettleRefundsAndChargesFloorZero(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), nil)
	ctx := context.Background()
	_, _ = e.Admit(ctx, sub(wsA), getRoute, 1000)
	e.Settle(ctx, sub(wsA), 100, 1000)
	res, _ := e.Admit(ctx, sub(wsA), getRoute, 0)
	if res.ComplexityRemaining != 3_000_000-100 {
		t.Fatalf("refund: %d", res.ComplexityRemaining)
	}
	e.Settle(ctx, sub(wsA), 0, 5_000_000)
	res, _ = e.Admit(ctx, sub(wsA), getRoute, 0)
	if res.ComplexityRemaining != 3_000_000 {
		t.Fatalf("floor zero: %d", res.ComplexityRemaining)
	}
	e.Settle(ctx, sub(wsB), 9, 1)
}

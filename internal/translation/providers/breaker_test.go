package providers_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var t0 = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

func newBr(cfg providers.BreakerConfig) (*providers.Breaker, *clock.FakeClock) {
	c := clock.Fake(t0)
	return providers.NewBreaker(c, cfg), c
}

func fail(t *testing.T, b *providers.Breaker, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		tk, err := b.Allow()
		if err != nil {
			t.Fatalf("allow %d: %v", i, err)
		}
		b.Done(tk, providers.ClassTransient)
	}
}

func TestBreakerOpensAtThresholdExactly(t *testing.T) {
	b, _ := newBr(providers.DefaultBreakerConfig())
	fail(t, b, 4)
	if b.State() != providers.Closed {
		t.Fatalf("4 failures must stay closed, got %v", b.State())
	}
	fail(t, b, 1)
	if b.State() != providers.Open {
		t.Fatalf("5 failures must open, got %v", b.State())
	}
	if _, err := b.Allow(); err != providers.ErrCircuitOpen {
		t.Fatalf("open must refuse, got %v", err)
	}
}

func TestBreakerSuccessResetsConsecutiveCount(t *testing.T) {
	b, _ := newBr(providers.DefaultBreakerConfig())
	fail(t, b, 4)
	tk, _ := b.Allow()
	b.Done(tk, providers.ClassNone)
	fail(t, b, 4)
	if b.State() != providers.Closed {
		t.Fatal("a success in between must reset the run of failures")
	}
}

func TestBreakerNeutralClassesDoNotCount(t *testing.T) {
	b, _ := newBr(providers.DefaultBreakerConfig())
	for _, c := range []providers.Class{providers.ClassQuota, providers.ClassAuth, providers.ClassBadLang, providers.ClassTooLarge, providers.ClassCanceled, providers.ClassUnsupported} {
		for i := 0; i < 10; i++ {
			tk, _ := b.Allow()
			b.Done(tk, c)
		}
	}
	if b.State() != providers.Closed {
		t.Fatal("only transient failures count")
	}
}

func TestBreakerOpenToHalfOpenAfterDuration(t *testing.T) {
	b, c := newBr(providers.DefaultBreakerConfig())
	fail(t, b, 5)
	c.Advance(59 * time.Second)
	if b.State() != providers.Open {
		t.Fatal("must stay open before 60s")
	}
	c.Advance(time.Second)
	if b.State() != providers.HalfOpen {
		t.Fatalf("must be half-open at 60s, got %v", b.State())
	}
}

func TestBreakerHalfOpenProbeLimit(t *testing.T) {
	b, c := newBr(providers.BreakerConfig{Threshold: 2, OpenFor: time.Minute, MaxProbes: 2, CloseAfter: 2})
	fail(t, b, 2)
	c.Advance(time.Minute)
	p1, e1 := b.Allow()
	p2, e2 := b.Allow()
	_, e3 := b.Allow()
	if e1 != nil || e2 != nil || e3 != providers.ErrCircuitOpen {
		t.Fatalf("exactly MaxProbes probes: %v %v %v", e1, e2, e3)
	}
	b.Done(p1, providers.ClassNone)
	if b.State() != providers.HalfOpen {
		t.Fatal("one of two successes must not close")
	}
	b.Done(p2, providers.ClassNone)
	if b.State() != providers.Closed {
		t.Fatal("CloseAfter successes must close")
	}
}

func TestBreakerProbeFailureReopensWithFreshTimer(t *testing.T) {
	b, c := newBr(providers.DefaultBreakerConfig())
	fail(t, b, 5)
	c.Advance(time.Minute)
	tk, _ := b.Allow()
	b.Done(tk, providers.ClassTransient)
	if b.State() != providers.Open {
		t.Fatal("failed probe must reopen")
	}
	c.Advance(59 * time.Second)
	if b.State() != providers.Open {
		t.Fatal("timer must restart from the failed probe")
	}
	c.Advance(time.Second)
	if b.State() != providers.HalfOpen {
		t.Fatal("half-open again after another 60s")
	}
}

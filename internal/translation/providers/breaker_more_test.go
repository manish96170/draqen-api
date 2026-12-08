package providers_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

func TestBreakerNeutralProbeReleasesSlot(t *testing.T) {
	b, c := newBr(providers.DefaultBreakerConfig())
	fail(t, b, 5)
	c.Advance(time.Minute)
	tk, _ := b.Allow()
	b.Done(tk, providers.ClassQuota)
	if b.State() != providers.HalfOpen {
		t.Fatal("neutral probe gives no verdict")
	}
	if _, err := b.Allow(); err != nil {
		t.Fatalf("slot must be free again: %v", err)
	}
}

func TestBreakerStaleTicketIgnored(t *testing.T) {
	b, _ := newBr(providers.DefaultBreakerConfig())
	old, _ := b.Allow()
	fail(t, b, 5)
	b.Done(old, providers.ClassNone)
	if b.State() != providers.Open {
		t.Fatal("a result from before the trip must not close the circuit")
	}
}

func TestBreakerConcurrent(t *testing.T) {
	b, c := newBr(providers.BreakerConfig{Threshold: 3, OpenFor: time.Second, MaxProbes: 1, CloseAfter: 1})
	var wg sync.WaitGroup
	var probes, maxProbes atomic.Int32
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				tk, err := b.Allow()
				if err != nil {
					c.Advance(300 * time.Millisecond)
					continue
				}
				if n := probes.Add(1); n > maxProbes.Load() {
					maxProbes.Store(n)
				}
				cls := providers.ClassNone
				if (g+i)%3 == 0 {
					cls = providers.ClassTransient
				}
				probes.Add(-1)
				b.Done(tk, cls)
				_ = b.State()
			}
		}(g)
	}
	wg.Wait()
}

func TestBreakerStaleFailureAfterRecoveryIgnored(t *testing.T) {
	b, c := newBr(providers.BreakerConfig{Threshold: 1, OpenFor: time.Minute})
	old, _ := b.Allow()
	fail(t, b, 1)
	c.Advance(time.Minute)
	pr, _ := b.Allow()
	b.Done(pr, providers.ClassNone)
	b.Done(old, providers.ClassTransient)
	if b.State() != providers.Closed {
		t.Fatal("a failure from an earlier generation must not reopen")
	}
}

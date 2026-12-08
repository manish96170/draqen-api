package smart

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
)

// 200 evaluations start at once against providers that ignore cancellation: the provider calls running or abandoned
// never exceed the cap, and the surplus is refused with the budget error.
func TestInflightLookupsAreBounded(t *testing.T) {
	const n = 200
	var cur, peak atomic.Int64
	release := make(chan struct{})
	prov := ctxProvider{func(context.Context) (Value, bool, error) {
		c := cur.Add(1)
		for p := peak.Load(); c > p && !peak.CompareAndSwap(p, c); p = peak.Load() {
		}
		<-release
		cur.Add(-1)
		return Value{}, false, nil
	}}
	envs := make([]*Env, n)
	for i := range envs {
		envs[i], _, _ = spent(t)
		envs[i].Provider = prov
	}
	tpl := mustParse(t, `{{issue.key}}`)
	var wg sync.WaitGroup
	var refused atomic.Int64
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(env *Env) {
			defer wg.Done()
			<-start
			if _, err := tpl.Eval(env, SinkText); codeOf(err) == CodeBudget {
				refused.Add(1)
			}
		}(envs[i])
	}
	close(start)
	wg.Wait()
	if p := peak.Load(); p > MaxInflightLookups {
		t.Fatalf("%d provider calls in flight at once, cap is %d", p, MaxInflightLookups)
	}
	if got := inflight.Load(); got > MaxInflightLookups || got == 0 {
		t.Fatalf("slots held by the still-running calls: %d", got)
	}
	if refused.Load() != n {
		t.Fatalf("every evaluation ends with the budget error, got %d of %d", refused.Load(), n)
	}
	close(release)
	waitInflight(t, 0)
}

func TestSlotIsReleasedWhenTheProviderReturns(t *testing.T) {
	for i := 0; i < 3*MaxInflightLookups; i++ {
		env, _, _ := newEnv(t)
		if _, err := mustParse(t, `{{issue.key}}`).Eval(env, SinkText); err != nil {
			t.Fatalf("sequential lookup %d: %v", i, err)
		}
	}
	waitInflight(t, 0)
}

// The reservation is atomic: of any number of simultaneous callers exactly the cap is granted.
func TestAcquireGrantsExactlyTheCap(t *testing.T) {
	for round := 0; round < 300; round++ {
		inflight.Store(0)
		var granted atomic.Int64
		var wg sync.WaitGroup
		gate := make(chan struct{})
		for i := 0; i < 128; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				if acquireLookup() {
					granted.Add(1)
				}
			}()
		}
		close(gate)
		wg.Wait()
		if granted.Load() != MaxInflightLookups || inflight.Load() != MaxInflightLookups {
			t.Fatalf("round %d granted %d, counter %d, cap %d", round, granted.Load(), inflight.Load(), MaxInflightLookups)
		}
	}
	inflight.Store(0)
}

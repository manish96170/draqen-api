package usage

import (
	"context"
	"runtime"
	"sync"
	"testing"
)

// Soft overshoot (RULE-8): N instances check against the stored total plus their OWN buffer, so the true total can pass the limit by at most
// the increments each instance admits between two of its flushes. The flushes here come from the real size trigger (FlushAt through Start),
// not from a manual call, with the instances running concurrently. The bound allows one extra flush window per instance for the increments
// admitted while its triggered flush is still running.
func TestSoftOvershootWithinBound(t *testing.T) {
	const instances, flushAt, limit, attempts = 5, 20, 1000, 400
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("translation.chars_per_month", limit)
	var wg sync.WaitGroup
	var mu sync.Mutex
	admitted := int64(0)
	for i := 0; i < instances; i++ {
		e, err := New(Deps{Store: r.st, Crossings: r.cr, Limits: r.lim, Clock: r.clk, Config: Config{FlushAt: flushAt}})
		if err != nil {
			t.Fatal(err)
		}
		e.Start()
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < attempts; n++ {
				if d, err := e.Check(ctx, ws, "translation_chars", 1); err == nil && d.Allowed {
					e.Add(ws, "translation_chars", "", 1)
					mu.Lock()
					admitted++
					mu.Unlock()
				}
				runtime.Gosched()
			}
			if err := e.Close(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	stored, _ := r.st.Total(ctx, ws, monthStart(t0), "translation_chars", "")
	if stored != admitted {
		t.Fatalf("stored %d != admitted %d: an increment was lost or doubled", stored, admitted)
	}
	if int64(r.st.applied) < admitted/(flushAt*2)+instances {
		t.Fatalf("only %d batches: the size trigger did not drive the flushes", r.st.applied)
	}
	if over, bound := admitted-limit, int64(instances*flushAt*2); over < 0 || over > bound {
		t.Fatalf("admitted %d over the limit %d, bound %d", admitted, limit, bound)
	}
}

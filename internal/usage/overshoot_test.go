package usage

import (
	"context"
	"runtime"
	"sync"
	"testing"
)

// Soft overshoot (RULE-8): N instances check against the stored total plus their OWN buffer, so the true total can pass the limit by at most
// the increments each instance admits between two of its flushes. The flushes here come from the real size trigger (FlushAt through Start),
// not from a manual call, with the instances running concurrently. Each instance misses the unflushed increments of the others (one window each) and the
// flushed totals of the others that its own 30 s read cache has not refreshed (one more window each), so the bound is 3 windows per instance
// including the increments admitted while its own triggered flush is being scheduled. A worker waits for its flush to drain once the trigger
// fires, so the test measures the window, not the scheduler.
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
				for spin := 0; e.buf.incs.Load() >= flushAt && spin < 1_000_000; spin++ { // the size trigger fired: let its flush drain
					runtime.Gosched()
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
	if over, bound := admitted-limit, int64(instances*flushAt*3); over < 0 || over > bound {
		t.Fatalf("admitted %d over the limit %d, bound %d", admitted, limit, bound)
	}
}

package usage

import (
	"context"
	"sync"
	"testing"
)

func TestReachedBoundaries(t *testing.T) {
	cases := []struct {
		used, limit, pct int64
		want             bool
	}{
		{79, 100, 80, false}, {80, 100, 80, true}, {94, 100, 95, false}, {95, 100, 95, true}, {99, 100, 100, false}, {100, 100, 100, true},
		{0, 100, 80, false}, {8, 10, 80, true}, {7, 10, 80, false}, {1 << 62, 1<<63 - 1, 100, false}, {1<<63 - 1, 1<<63 - 1, 100, true},
		{19, 24, 80, false}, {20, 24, 80, true}, // ceil(19.2) = 20
	}
	for _, c := range cases {
		if got := reached(c.used, c.limit, c.pct); got != c.want {
			t.Errorf("reached(%d,%d,%d) = %v, want %v", c.used, c.limit, c.pct, got, c.want)
		}
	}
}

func TestStepsEmitOnceEach(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("translation.chars_per_month", 100)
	for _, n := range []int64{79, 1, 15, 4, 1, 50} {
		r.e.Add(ws, "translation_chars", "", n)
		if err := r.e.Flush(ctx); err != nil {
			t.Fatal(err)
		}
	}
	got := r.cr.kinds()
	if got[KindWarning80] != 1 || got[KindWarning95] != 1 || got[KindLimitReached] != 1 || len(got) != 3 {
		t.Fatalf("kinds = %v", got)
	}
	c := r.cr.emitted[2]
	if c.Behavior != BehaviorBlocked || c.Resource != "translation_chars" || c.Limit != 100 {
		t.Fatalf("limit_reached = %+v", c)
	}
}

func TestUnlimitedAndZeroLimitNeverCross(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.e.Add(ws, "translation_chars", "", 1_000_000)
	r.lim.set("translation.chars_per_month", 0)
	r.e.Add(ws, "translation_chars", "", 5)
	if err := r.e.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(r.cr.emitted); n != 0 {
		t.Fatalf("emitted %d events", n)
	}
}

// 50 flushers racing for the same crossing: the unique claim lets exactly one event out per step.
func TestFiftyConcurrentFlushersEmitOnce(t *testing.T) {
	r := newRig(t, Config{FlushAt: 1 << 30})
	ctx := context.Background()
	r.lim.set("translation.chars_per_month", 100)
	engines := make([]*Engine, 50)
	for i := range engines {
		e, err := New(Deps{Store: r.st, Crossings: r.cr, Limits: r.lim, Clock: r.clk, Config: Config{FlushAt: 1 << 30}})
		if err != nil {
			t.Fatal(err)
		}
		e.Add(ws, "translation_chars", "", 2) // 50 x 2 = 100, every step is crossed
		engines[i] = e
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, e := range engines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if err := e.Flush(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	close(start)
	wg.Wait()
	got := r.cr.kinds()
	if got[KindWarning80] != 1 || got[KindWarning95] != 1 || got[KindLimitReached] != 1 {
		t.Fatalf("kinds = %v, want one of each", got)
	}
	// Same engine, many goroutines: Flush serialises, still one event.
	for g := 0; g < 50; g++ {
		wg.Add(1)
		go func() { defer wg.Done(); engines[0].Add(ws, "translation_chars", "", 1); _ = engines[0].Flush(ctx) }()
	}
	wg.Wait()
	if got := r.cr.kinds(); got[KindLimitReached] != 1 {
		t.Fatalf("after reflush kinds = %v", got)
	}
}

func TestFailedRecordIsRetriedNextFlush(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("translation.chars_per_month", 10)
	r.cr.err = errBoom
	r.e.Add(ws, "translation_chars", "", 10)
	if err := r.e.Flush(ctx); err != nil {
		t.Fatalf("a failed crossing must not fail the counter flush: %v", err)
	}
	if len(r.cr.emitted) != 0 {
		t.Fatal("nothing recorded yet")
	}
	r.cr.err = nil
	if err := r.e.Flush(ctx); err != nil { // empty buffer: retry only
		t.Fatal(err)
	}
	if got := r.cr.kinds(); got[KindLimitReached] != 1 || got[KindWarning80] != 1 {
		t.Fatalf("kinds = %v", got)
	}
}

func TestComponentMetricsSumForOneLimit(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("ai.tokens_per_month", 100)
	r.e.Add(ws, "ai_tokens_in", "", 60)
	r.e.Add(ws, "ai_tokens_out", "", 40)
	if err := r.e.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if r.cr.kinds()[KindLimitReached] != 1 {
		t.Fatalf("kinds = %v", r.cr.kinds())
	}
}

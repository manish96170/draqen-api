package ratelimit

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Two instances share one persisted bucket. Accuracy bound (06 13.8): the admitted total exceeds the capacity by at most
// instances x FlushAfter requests.
func TestTwoInstanceAccuracyBound(t *testing.T) {
	const capacity, flushAfter, instances = 100, 10, 2
	clk := clock.Fake(t0)
	st := newMem(clk)
	mod := func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {capacity, 0}} }
	es := []*Engine{newEngine(t, clk, st, mod), newEngine(t, clk, st, mod)}
	admitted, sinceFlush := 0, [instances]int{}
	for i := 0; i < 400; i++ {
		n := i % instances
		if _, err := es[n].Admit(context.Background(), sub(wsA), getRoute, 1); err == nil {
			admitted++
			sinceFlush[n]++
		}
		if sinceFlush[n] >= flushAfter {
			sinceFlush[n] = 0
			if err := es[n].Flush(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if admitted < capacity || admitted > capacity+instances*flushAfter {
		t.Fatalf("admitted %d, want %d..%d", admitted, capacity, capacity+instances*flushAfter)
	}
	t.Logf("capacity %d, admitted %d across %d instances", capacity, admitted, instances)
}

func TestFlushRefreshesLocalViewFromMergedLevel(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	mod := func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {10, 0}} }
	a, b := newEngine(t, clk, st, mod), newEngine(t, clk, st, mod)
	ctx := context.Background()
	for i := 0; i < 6; i++ {
		_, _ = a.Admit(ctx, sub(wsA), getRoute, 1)
	}
	_ = a.Flush(ctx)
	_ = b.Flush(ctx)
	for i := 0; i < 4; i++ {
		_, _ = b.Admit(ctx, sub(wsA), getRoute, 1)
	}
	_ = b.Flush(ctx)
	if _, err := b.Admit(ctx, sub(wsA), getRoute, 1); err == nil {
		t.Fatal("10 shared requests were admitted; the 11th must be denied after the merge")
	}
}

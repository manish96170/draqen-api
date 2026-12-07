package events

import (
	"context"
	"testing"
	"time"
)

// Round 7, finding 1: the recheck budget is a quarter of what is left of the caller's deadline and nothing above it: when that is too little to be worth it, the rechecks
// are skipped for the pass. With 500 microseconds, a failing gap handler that honours its context must not keep the main scan from reading a page; with a few
// milliseconds it is skipped too; with 40 ms it gets 10 ms and the scan the rest.
func TestTinyDeadlinesNeverLetTheRechecksTakeTheCall(t *testing.T) {
	for _, d := range []time.Duration{500 * time.Microsecond, 2 * time.Millisecond, 6 * time.Millisecond, 40 * time.Millisecond} {
		t.Run(d.String(), func(t *testing.T) {
			w := newWorld(t)
			gapsWithSlowFailingHandlers(t, w, 1)
			w.addMany(100, 109, true)
			before := len(w.froms)
			for i := 0; i < 10; i++ {
				ctx, cancel := context.WithTimeout(context.Background(), d)
				w.clk.Advance(gapRecheck)
				_, _ = w.catchUp(ctx)
				cancel()
			}
			if len(w.froms) == before {
				t.Fatalf("no page was read in 10 calls of %v: the rechecks took every call", d)
			}
			if d >= 40*time.Millisecond && w.effect(109) != 1 {
				t.Fatal("with room for a page the healthy rows behind the failing gap are handled")
			}
		})
	}
}

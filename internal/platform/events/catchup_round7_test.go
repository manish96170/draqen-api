package events

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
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

// Round 7, finding 3: the abandoned positions and the pending rows share ONE budget, in time and in attempts: with four slow failing ones of each the main scan starts
// after a quarter of the call (it used to start after two quarters, one scope each), and the two together make at most maxRecheckFeeds attempts.
func TestGapsAndPendingRowsShareOneRecheckBudget(t *testing.T) {
	withTimeouts(t, 800*time.Millisecond, 200*time.Millisecond)
	w := newWorld(t)
	attempts, mu := gapsWithSlowFailingHandlers(t, w, 4)
	w.addMany(200, 203, false) // pending rows: unrelayed below the cursor
	w.add(204, true)
	w.clk.Advance(gapRecheck)
	_, _ = w.catchUp(context.Background()) // the gap handlers are slow and failing: the pass fails, its pending rows are remembered
	slow := w.onFeedC
	for n := 200; n <= 203; n++ {
		w.mark(n)
	}
	var start time.Time
	var firstPage time.Duration
	var once sync.Once
	w.onFeedC = func(ctx context.Context, id uuid.UUID) error {
		for n := 200; n <= 203; n++ {
			if id == w.rows[n].id {
				mu.Lock()
				attempts[id]++
				mu.Unlock()
				<-ctx.Done()
				return ctx.Err()
			}
		}
		return slow(ctx, id)
	}
	w.onPage = func(Position, int) error {
		once.Do(func() { firstPage = time.Since(start) })
		return nil
	}
	w.addMany(300, 309, true)
	w.clk.Advance(gapBackoffMax)
	start = time.Now()
	_, _ = w.catchUp(context.Background())
	mu.Lock()
	total := 0
	for _, n := range attempts {
		total += n
	}
	mu.Unlock()
	if firstPage > 300*time.Millisecond {
		t.Fatalf("the main scan started after %v of an 800 ms call (a quarter is 200 ms)", firstPage)
	}
	if total > 2*maxRecheckFeeds || w.effect(309) != 1 { // total counts the first call's attempts as well
		t.Fatalf("%d attempts, row 309 effect %d", total, w.effect(309))
	}
}

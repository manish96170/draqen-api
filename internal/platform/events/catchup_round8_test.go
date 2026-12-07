package events

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// spanning makes the pass of the next calls span several calls (one small page per call), so that the unrelayed rows of its first page stay pending below its cursor.
func spanning(t *testing.T, w *world, limit int) {
	old := catchupLimit
	catchupLimit = limit
	t.Cleanup(func() { catchupLimit = old })
	w.d.cfg.PassBudget = time.Nanosecond
}

// Round 8: the abandoned positions and the pending rows share ONE parent budget (a quarter of the call), half of it and five attempts each. Eight slow failing abandoned
// positions and eight slow failing pending rows: the main scan starts within a quarter of the 800 ms call (the end-of-pass settlement does not take a second quarter).
func TestGapsAndPendingRowsShareOneParentBudget(t *testing.T) {
	withTimeouts(t, 800*time.Millisecond, 200*time.Millisecond)
	w := newWorld(t)
	attempts, mu := gapsWithSlowFailingHandlers(t, w, 4)
	spanning(t, w, 4)
	w.addMany(200, 203, false)
	w.addMany(204, 230, true)
	w.clk.Advance(gapRecheck)
	_, _ = w.catchUp(context.Background()) // page [200..203]: pending below the cursor
	for n := 200; n <= 203; n++ {
		w.mark(n)
	}
	slow := w.onFeedC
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
	var start time.Time
	var firstPage time.Duration
	var once sync.Once
	w.onPage = func(Position, int) error { once.Do(func() { firstPage = time.Since(start) }); return nil }
	w.clk.Advance(gapBackoffMax)
	start = time.Now()
	_, _ = w.catchUp(context.Background())
	mu.Lock()
	n := 0
	for _, a := range attempts {
		n += a
	}
	mu.Unlock()
	if firstPage > 300*time.Millisecond {
		t.Fatalf("the main scan started after %v of an 800 ms call (a quarter is 200 ms)", firstPage)
	}
	if n > maxRecheckFeeds {
		t.Fatalf("%d recheck attempts in the pass", n)
	}
}

// Ten failing abandoned positions used to take every attempt of the pass: now the pending rows have five of their own and are attempted in the same pass.
func TestFailingGapsDoNotStarveThePendingRows(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 10, false)
	w.addMany(11, 12, true)
	w.ageOut()
	spanning(t, w, 4)
	w.addMany(200, 203, false)
	w.addMany(204, 230, true)
	w.clk.Advance(gapRecheck)
	_, _ = w.catchUp(context.Background()) // page [200..203]
	for n := 1; n <= 10; n++ {
		w.mark(n)
	}
	for n := 200; n <= 203; n++ {
		w.mark(n)
	}
	var mu sync.Mutex
	gap, pend := 0, 0
	w.onFeed = func(id uuid.UUID) error {
		mu.Lock()
		defer mu.Unlock()
		for n := 1; n <= 10; n++ {
			if id == w.rows[n].id {
				gap++
				return errBoom
			}
		}
		for n := 200; n <= 203; n++ {
			if id == w.rows[n].id {
				pend++
			}
		}
		return nil
	}
	_, _ = w.catchUp(context.Background())
	mu.Lock()
	defer mu.Unlock()
	if gap != maxRecheckFeeds/2 || pend < 4 { // (the pending rows are settled at the start, and read again by the scan that then goes on from the tip)
		t.Fatalf("%d attempts on the failing gaps (five at most), %d on the pending rows (all four are attempted in the same pass)", gap, pend)
	}
}

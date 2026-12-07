package events

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// withTimeouts scales the call and handler timeouts down (the ratios are the production ones: a call is four handler timeouts, the rechecks a quarter of a call).
func withTimeouts(t *testing.T, call, op time.Duration) {
	oc, oo := catchupCall, opTimeout
	catchupCall, opTimeout = call, op
	t.Cleanup(func() { catchupCall, opTimeout = oc, oo })
}

// gapsWithSlowFailingHandlers records n abandoned positions (rows 1..n), relays them, and makes their handlers slow and failing: each blocks until its context ends.
func gapsWithSlowFailingHandlers(t *testing.T, w *world, n int) (attempts map[uuid.UUID]int, mu *sync.Mutex) {
	t.Helper()
	w.addMany(1, n, false)
	w.addMany(n+1, n+2, true)
	for w.clk.Now().Sub(t0) <= gapMaxAge+time.Minute {
		_, _ = w.catchUp(context.Background())
		w.clk.Advance(time.Minute)
	}
	_, _ = w.catchUp(context.Background())
	if w.gaps() != n {
		t.Fatalf("%d gaps", w.gaps())
	}
	for i := 1; i <= n; i++ {
		w.mark(i)
	}
	attempts, mu = map[uuid.UUID]int{}, &sync.Mutex{}
	slow := map[uuid.UUID]bool{}
	for i := 1; i <= n; i++ {
		slow[w.rows[i].id] = true
	}
	w.onFeedC = func(ctx context.Context, id uuid.UUID) error {
		if !slow[id] {
			return nil
		}
		mu.Lock()
		attempts[id]++
		mu.Unlock()
		<-ctx.Done()
		return ctx.Err()
	}
	return attempts, mu
}

// Round 6, finding 1: four slow failing abandoned positions used to take the whole call (four handler timeouts) before the main scan began. The rechecks now have a
// quarter of the call and ten attempts; the healthy rows behind them are handled by the same call, at the production ratio and with a short deadline of the caller.
func TestSlowFailingGapHandlersLeaveTheCallToTheMainScan(t *testing.T) {
	for _, name := range []string{"the whole call", "a short deadline"} {
		t.Run(name, func(t *testing.T) {
			withTimeouts(t, 800*time.Millisecond, 200*time.Millisecond)
			w := newWorld(t)
			attempts, mu := gapsWithSlowFailingHandlers(t, w, 4)
			w.addMany(100, 109, true) // the healthy rows behind the gaps
			ctx := context.Background()
			if name == "a short deadline" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 400*time.Millisecond)
				defer cancel()
			}
			w.clk.Advance(gapRecheck)
			_, _ = w.d.CatchUpDue(ctx, 10)
			for n := 100; n <= 109; n++ {
				if w.effect(n) != 1 {
					t.Fatalf("healthy row %d was starved by the failing gap handlers", n)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if got := len(attempts); got != 1 {
				t.Fatalf("the rechecks must stop at their budget: %d positions attempted", got)
			}
		})
	}
}

// Every abandoned position gets its turn: 25 failing positions, ten attempts per pass, the start rotates, and the one whose handler works (the last) is delivered by the
// third pass.
func TestEveryAbandonedPositionGetsItsTurn(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 25, false)
	w.addMany(26, 27, true)
	for w.clk.Now().Sub(t0) <= gapMaxAge+time.Minute {
		_, _ = w.catchUp(context.Background())
		w.clk.Advance(time.Minute)
	}
	_, _ = w.catchUp(context.Background())
	for i := 1; i <= 25; i++ {
		w.mark(i)
	}
	var mu sync.Mutex
	attempts := map[uuid.UUID]int{}
	w.onFeed = func(id uuid.UUID) error {
		mu.Lock()
		defer mu.Unlock()
		attempts[id]++
		if id == w.rows[25].id {
			return nil
		}
		return errBoom
	}
	for pass := 1; pass <= 3; pass++ {
		w.clk.Advance(2 * time.Minute)
		_, _ = w.d.CatchUpDue(context.Background(), 10)
		mu.Lock()
		total := 0
		for _, n := range attempts {
			total += n
		}
		mu.Unlock()
		if total > pass*maxRecheckFeeds {
			t.Fatalf("pass %d: %d attempts, at most %d a pass", pass, total, maxRecheckFeeds)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for i := 1; i <= 25; i++ {
		if attempts[w.rows[i].id] == 0 {
			t.Fatalf("position %d never had its turn", i)
		}
	}
	if w.effect(25) != 1 {
		t.Fatal("the position whose handler works must be delivered")
	}
}

// The pending rows (unrelayed rows below the cursor, relayed since) have the same budget: four slow failing ones do not starve the rows behind them either.
func TestSlowFailingPendingRowsLeaveTheCallToTheMainScan(t *testing.T) {
	withTimeouts(t, 800*time.Millisecond, 200*time.Millisecond)
	w := newWorld(t)
	w.addMany(1, 4, false)
	w.addMany(5, 6, true)
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 4; n++ {
		w.mark(n)
	}
	w.onFeedC = func(ctx context.Context, id uuid.UUID) error {
		for n := 1; n <= 4; n++ {
			if id == w.rows[n].id {
				<-ctx.Done()
				return ctx.Err()
			}
		}
		return nil
	}
	w.addMany(7, 16, true)
	w.clk.Advance(gapBackoff)
	_, _ = w.catchUp(context.Background())
	for n := 7; n <= 16; n++ {
		if w.effect(n) != 1 {
			t.Fatalf("row %d behind the slow failing pending rows was starved", n)
		}
	}
}

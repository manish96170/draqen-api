package events

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// With almost no time (a deadline under 20 ms) the pass probes: one bounded Deliver on one family, the two families in turn. A relayed abandoned position is fed within two
// calls, and no call makes more than one probe feed.
func TestProbesServeTheAbandonedPositionsWhenThereIsAlmostNoTime(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 3, true)
	w.ageOut()
	spanning(t, w, 4)
	w.addMany(200, 203, false) // pending rows too: the probe alternates between the two families
	w.addMany(204, 230, true)
	w.clk.Advance(gapRecheck)
	_, _ = w.catchUp(context.Background())
	w.mark(1)
	var mu sync.Mutex
	feeds := 0
	w.onFeed = func(id uuid.UUID) error {
		mu.Lock()
		defer mu.Unlock()
		if id == w.rows[1].id {
			feeds++
		}
		return nil
	}
	for call := 1; call <= 2; call++ {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
		before := func() int { mu.Lock(); defer mu.Unlock(); return feeds }()
		w.clk.Advance(gapBackoffMax)
		_, _ = w.catchUp(ctx)
		cancel()
		mu.Lock()
		if feeds-before > 1 {
			t.Fatalf("call %d: %d probe feeds", call, feeds-before)
		}
		mu.Unlock()
	}
	mu.Lock()
	defer mu.Unlock()
	if feeds != 1 || w.gaps() != 0 {
		t.Fatalf("the abandoned position must be fed within two probe turns: %d feeds, %d gaps", feeds, w.gaps())
	}
}

// The end-of-pass settlement spends what is left of the same parent scope: a pending row that becomes relayed during the pass, with a slow failing handler, cannot keep the
// call beyond the recheck deadline (a quarter of the call) plus the scan.
func TestTheEndSettlementNeverExceedsTheParentBudget(t *testing.T) {
	withTimeouts(t, 800*time.Millisecond, 200*time.Millisecond)
	w := newWorld(t)
	w.addMany(1, 4, false)
	w.addMany(5, 8, true)
	w.onRead = func(call int) {
		if call == 1 {
			for n := 1; n <= 4; n++ {
				w.mark(n)
			}
		}
	}
	var mu sync.Mutex
	feeds := 0
	w.onFeedC = func(ctx context.Context, id uuid.UUID) error {
		for n := 1; n <= 4; n++ {
			if id == w.rows[n].id {
				mu.Lock()
				feeds++
				mu.Unlock()
				<-ctx.Done()
				return ctx.Err()
			}
		}
		return nil
	}
	start := time.Now()
	_, _ = w.catchUp(context.Background())
	took := time.Since(start)
	mu.Lock()
	defer mu.Unlock()
	if feeds > maxRecheckFeeds/2 || took > 200*time.Millisecond+150*time.Millisecond {
		t.Fatalf("%d feeds, %v: the end settlement must stay inside the pass's quarter of the call", feeds, took)
	}
}

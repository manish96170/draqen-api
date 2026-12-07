package events

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Round 7, finding 2: keeping the cursor behind remembered blockers assumes no row commits below it afterwards. The exposure is bounded: at least every fullEvery a pass
// starts again at the tip. A row that committed late below the cursor is not seen before that (documented), and is handled within it.
func TestALateCommitBelowTheCursorIsFoundWithinTheFullPassBound(t *testing.T) {
	w := newWorld(t)
	w.add(10, false)
	w.addMany(20, 40, true)
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.add(15, true) // commits below the cursor (and above the blocker) after the pass went by
	w.clk.Set(time.UnixMicro(w.state().NextAt))
	_, _ = w.catchUp(context.Background())
	if w.effect(15) != 0 {
		t.Fatal("inside the bound the late row is not looked for (the documented exposure)")
	}
	found := false
	for i := 0; i < 8 && !found; i++ {
		w.clk.Advance(fullEvery / 2)
		_, _ = w.catchUp(context.Background())
		found = w.effect(15) == 1
	}
	if !found {
		t.Fatal("the late row was never found")
	}
	if got := w.m.get("consumer_catchup_unresolved_total"); got != 0 {
		t.Fatalf("%v", got)
	}
}

// Eight failing abandoned positions and eight failing pending rows: one pass makes at most maxRecheckFeeds attempts on the sixteen together.
func TestGapsAndPendingRowsShareOneAttemptCounter(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 8, false)
	w.addMany(9, 10, true)
	w.ageOut()
	w.addMany(200, 207, false)
	w.add(208, true)
	w.clk.Advance(gapRecheck)
	_, _ = w.catchUp(context.Background())
	for n := 1; n <= 8; n++ {
		w.mark(n)
	}
	for n := 200; n <= 207; n++ {
		w.mark(n)
	}
	attempts := 0
	var mu sync.Mutex
	w.onFeed = func(uuid.UUID) error {
		mu.Lock()
		attempts++
		mu.Unlock()
		return errBoom
	}
	w.clk.Advance(gapBackoffMax)
	_, _ = w.catchUp(context.Background())
	if attempts > maxRecheckFeeds || attempts == 0 {
		t.Fatalf("%d attempts in one pass, at most %d", attempts, maxRecheckFeeds)
	}
}

// When the last blocker is handled the tip moves up to the cursor only if this pass read the rows from the tip; a pass that went on from a kept cursor starts again at
// the tip first, so a late commit below the cursor is found whenever the blockers are settled, within the bound or after it.
func TestSettlingTheBlockersFromAKeptCursorReadsAgainFromTheTip(t *testing.T) {
	for _, late := range []time.Duration{time.Minute, 6 * time.Minute} {
		w := newWorld(t)
		w.add(10, false)
		w.addMany(20, 40, true)
		_, _ = w.catchUp(context.Background())
		w.add(15, true)
		w.clk.Advance(late)
		w.mark(10)
		if _, err := w.catchUp(context.Background()); err != nil {
			t.Fatal(err)
		}
		if w.effect(15) != 1 || w.state().Tip != pos(40) || w.effect(10) != 1 {
			t.Fatalf("after %v: late row effect %d, %+v", late, w.effect(15), w.state())
		}
	}
}

// The expiry (the tip jumping over the blockers) waits for a pass that read the rows from the tip: from a kept cursor a late row below it has not been looked for. The
// first pass after the hour only starts again at the tip; the next one finds the late row and abandons the blocker.
func TestTheExpiryWaitsForAPassFromTheTip(t *testing.T) {
	w := newWorld(t)
	w.add(10, false)
	w.addMany(20, 40, true)
	_, _ = w.catchUp(context.Background())
	w.add(15, true) // a late commit below the kept cursor
	w.clk.Advance(gapMaxAge + time.Minute)
	_, _ = w.catchUp(context.Background())
	if s := w.state(); s.Tip != (Position{}) || len(s.Gaps) != 0 || w.effect(15) != 0 {
		t.Fatalf("the pass from the kept cursor must not abandon: %+v", s)
	}
	w.clk.Advance(gapBackoffMax)
	_, _ = w.catchUp(context.Background())
	if s := w.state(); s.Tip != pos(40) || len(s.Gaps) != 1 || w.effect(15) != 1 {
		t.Fatalf("the pass from the tip finds the late row and abandons the blocker: %+v", s)
	}
}

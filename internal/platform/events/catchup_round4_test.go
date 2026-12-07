package events

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Round 4, finding 1: more unrelayed rows than the pass remembers, and a pass budget of one page. The pass is never restarted: every call moves the cursor forward,
// reaches the healthy rows behind the unrelayed ones, ends behind them (which starts the expiry clock), and the expiry records the first ones as abandoned positions and
// counts the rest as overflow. (It used to restart at the tip every call and read the same page for ever.)
func TestMoreUnrelayedRowsThanRememberedNeverStopTheCursor(t *testing.T) {
	w := newWorld(t)
	w.d.cfg.PassBudget = time.Nanosecond // one page per call
	w.addMany(1, 150, false)
	w.addMany(151, 2500, true)
	last := Position{}
	for i := 0; i < 3; i++ {
		if _, err := w.catchUp(context.Background()); err != nil {
			t.Fatal(err)
		}
		if s := w.state(); !last.Less(s.Cursor) && i < 2 {
			t.Fatalf("call %d: the cursor did not move forward: %+v", i, s)
		} else if i < 2 {
			last = s.Cursor
		}
	}
	s := w.state()
	if w.effect(2500) != 1 || w.effect(1500) != 1 || s.GapSince == 0 || s.Tip != (Position{}) {
		t.Fatalf("the healthy rows behind the unrelayed ones are handled and the expiry clock runs: %+v", s)
	}
	for i := 0; i < 80 && len(w.state().Gaps) == 0; i++ { // the expiry, a minute at a time
		w.clk.Advance(time.Minute)
		_, _ = w.catchUp(context.Background())
	}
	s = w.state()
	if s.Tip != pos(2500) || len(s.Gaps) != maxGapRows || w.m.get("consumer_catchup_abandoned_overflow_total") != 50 || w.m.get("consumer_catchup_unresolved_total") != 1 {
		t.Fatalf("%d gaps, overflow %v: %+v", len(s.Gaps), w.m.get("consumer_catchup_abandoned_overflow_total"), s)
	}
}

// Round 4, finding 2: a pending row (an unrelayed row the pass saw below its cursor, relayed since) whose handler keeps failing does not stop the main scan. The pass
// reads on to the healthy rows behind it, fails after its scan, and keeps the expiry clock running (GapSince).
func TestAFailingPendingRowDoesNotStopTheMainScan(t *testing.T) {
	old := catchupLimit
	catchupLimit = 2
	t.Cleanup(func() { catchupLimit = old })
	w := newWorld(t)
	w.d.cfg.PassBudget = time.Nanosecond // one page per call
	w.add(1, false)
	w.addMany(2, 6, true)
	if _, err := w.catchUp(context.Background()); err != nil { // page [1 2]: row 1 is pending below the cursor
		t.Fatal(err)
	}
	w.onFeed = func(id uuid.UUID) error {
		if id == w.rows[1].id {
			return errBoom
		}
		return nil
	}
	w.mark(1) // relayed, and its handler is down
	if _, err := w.catchUp(context.Background()); !errors.Is(err, errBoom) {
		t.Fatalf("%v", err)
	}
	if w.effect(3) != 1 || w.effect(4) != 1 || w.effect(1) != 0 {
		t.Fatalf("the healthy rows behind the failing pending row must be read: %+v", w.state())
	}
	w.clk.Advance(gapBackoffMax)
	for i := 0; i < 3; i++ {
		_, _ = w.catchUp(context.Background())
		w.clk.Advance(gapBackoffMax)
	}
	if s := w.state(); w.effect(6) != 1 || s.GapSince == 0 {
		t.Fatalf("the pass reaches the end behind the failing row and the clock runs: %+v", s)
	}
}

// A blocker that is relayed while the pass reads is not judged stale or abandoned at the end of the pass: it is reread by position first, handled, and the pass ends clean.
func TestABlockerRelayedDuringThePassIsSettledAtItsEnd(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 3, true)
	w.onRead = func(call int) {
		if call == 1 {
			w.mark(1)
		}
	}
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := w.state(); s.Tip != pos(3) || s.GapSince != 0 || s.NextAt != 0 || w.effect(1) != 1 {
		t.Fatalf("%+v", s)
	}
}

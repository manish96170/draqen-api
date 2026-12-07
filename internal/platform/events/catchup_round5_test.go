package events

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Round 5: 110 unrelayed rows (ten more than a pass remembers), then one relayed row whose handler fails for ever, then healthy rows. The failing row does not stop the
// scan (the healthy rows behind it are handled by the first pass), the ten rows beyond the limit are found by the next pass from the tip once relayed, the pass ends
// blocked so the one hour clock runs, and the expiry records the first 100 unrelayed positions as abandoned and counts the failing row as overflow.
func TestAPoisonRowAndOverflowedBlockersNeverHoldTheStreamBack(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 110, false)
	w.addMany(111, 131, true)
	w.onFeed = func(id uuid.UUID) error {
		if id == w.rows[111].id {
			return errBoom
		}
		return nil
	}
	if _, err := w.catchUp(context.Background()); err == nil {
		t.Fatal("the failing row fails the pass")
	}
	for n := 112; n <= 131; n++ {
		if w.effect(n) != 1 {
			t.Fatalf("healthy row %d behind the failing row was not handled by the first pass", n)
		}
	}
	if s := w.state(); s.GapSince == 0 || s.Tip != (Position{}) || w.m.get("consumer_catchup_poison_total") != 1 {
		t.Fatalf("the clock must run and the tip stay below the failing row: %+v", s)
	}
	for n := 101; n <= 110; n++ {
		w.mark(n) // the ten rows beyond the limit are relayed
	}
	var gaps int
	for h := 0; h < 48 && gaps == 0; h++ {
		w.clk.Advance(time.Hour)
		_, _ = w.d.CatchUpDue(context.Background(), 10)
		gaps = w.gaps()
	}
	for n := 101; n <= 110; n++ {
		if w.effect(n) != 1 {
			t.Fatalf("row %d (beyond the limit, relayed later) was not found", n)
		}
	}
	s := w.state()
	if gaps != 100 || s.Tip != pos(131) || w.m.get("consumer_catchup_unresolved_total") != 1 || w.m.get("consumer_catchup_abandoned_overflow_total") != 1 || w.effect(111) != 0 || s.GapSince != 0 {
		t.Fatalf("after the hour: %d gaps, overflow %v: %+v", gaps, w.m.get("consumer_catchup_abandoned_overflow_total"), s)
	}
	for h := 0; h < 30; h++ { // the 24 hour recheck ends
		w.clk.Advance(time.Hour)
		_, _ = w.d.CatchUpDue(context.Background(), 10)
	}
	if w.gaps() != 0 || w.m.get("consumer_catchup_abandoned_forgotten_total") != 100 || w.state().Due {
		t.Fatalf("%+v", w.state())
	}
}

// Several handler failures in a row are not bad rows but a handler or a database that is down: the pass stops there and fails, nothing is recorded as poison beyond them.
func TestSeveralFailuresInARowEndThePass(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 50, true)
	w.onFeed = func(uuid.UUID) error { return errBoom }
	if _, err := w.catchUp(context.Background()); err == nil {
		t.Fatal("the pass fails")
	}
	if got := w.m.get("consumer_catchup_poison_total"); got != float64(maxFeedFails-1) {
		t.Fatalf("%v rows recorded", got)
	}
}

// Failures that are not in a row never end a pass: a bad row every third row, all the healthy rows around them are handled by one pass.
func TestScatteredFailingRowsNeverEndThePass(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 30, true)
	w.onFeed = func(id uuid.UUID) error {
		for n := 3; n <= 30; n += 3 {
			if id == w.rows[n].id {
				return errBoom
			}
		}
		return nil
	}
	_, _ = w.catchUp(context.Background())
	for n := 1; n <= 30; n++ {
		if want := map[bool]int{true: 0, false: 1}[n%3 == 0]; w.effect(n) != want {
			t.Fatalf("row %d: effect %d", n, w.effect(n))
		}
	}
}

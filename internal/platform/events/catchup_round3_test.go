package events

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func (w *world) gaps() int { return len(w.state().Gaps) }

// Round 3, finding 1: the abandoned positions are rechecked first in every pass, whatever the scan does. A later row whose handler keeps failing fails every
// pass; the gap row relayed after 23 hours is still delivered when the next pass runs after 24 hours, before the pass fails at the later row.
func TestAGapRowIsDeliveredWhileALaterRowKeepsFailing(t *testing.T) {
	w := newWorld(t)
	expire(t, w)
	w.add(4, true)
	later := w.rows[4].id
	w.onFeed = func(id uuid.UUID) error {
		if id == later {
			return errBoom
		}
		return nil
	}
	for i := 0; i < 23*2; i++ { // 23 hours of failing passes
		w.clk.Advance(30 * time.Minute)
		_, _ = w.d.CatchUpDue(context.Background(), 10)
	}
	w.mark(1)
	w.clk.Advance(2 * time.Hour) // past the 24 hours since the position was abandoned
	if _, err := w.d.CatchUpDue(context.Background(), 10); !errors.Is(err, errBoom) {
		t.Fatalf("the later row still fails the pass: %v", err)
	}
	if gs := w.state().Gaps; w.effect(1) != 1 || w.effect(4) != 0 || len(gs) != 1 || gs[0].Pos != pos(4) {
		t.Fatalf("the gap row must be delivered first (row 4 is abandoned and retried): effect %d, gaps %+v", w.effect(1), gs)
	}
}

// A scan that never completes (the backlog grows as fast as it is read, every pass runs out of budget) still delivers the gap row.
func TestAGapRowIsDeliveredWhileTheScanNeverCompletes(t *testing.T) {
	old := passBudget
	passBudget = 5 * time.Millisecond
	t.Cleanup(func() { passBudget = old })
	w := newWorld(t)
	expire(t, w)
	next := 4
	w.onRead = func(int) { w.addMany(next, next+999, true); next += 1000 }
	w.onPage = func(Position, int) error { time.Sleep(10 * time.Millisecond); return nil }
	for i := 0; i < 24; i++ {
		w.clk.Advance(time.Hour)
		if i == 22 {
			w.mark(1)
		}
		_, _ = w.d.CatchUpDue(context.Background(), 10)
	}
	if w.effect(1) != 1 || w.gaps() != 0 || w.state().Tip == pos(next-1) {
		t.Fatalf("effect %d, gaps %d", w.effect(1), w.gaps())
	}
}

// A relayed gap row is never forgotten undelivered: its own handler fails past the 24 hours, the position stays, and it is delivered when the handler works.
func TestARelayedGapRowWhoseHandlerFailsIsKept(t *testing.T) {
	w := newWorld(t)
	expire(t, w)
	w.mark(1)
	fail := true
	w.onFeed = func(id uuid.UUID) error {
		if id == w.rows[1].id && fail {
			return errBoom
		}
		return nil
	}
	w.clk.Advance(gapRecheck)
	if _, err := w.d.CatchUpDue(context.Background(), 10); err == nil || w.state().NextAt != w.clk.Now().Add(gapBackoff).UnixMicro() {
		t.Fatalf("a failing gap handler fails the pass and starts the back-off: %v %+v", err, w.state())
	}
	for i := 0; i < 26; i++ {
		w.clk.Advance(time.Hour)
		_, _ = w.d.CatchUpDue(context.Background(), 10)
	}
	if w.gaps() != 1 || w.effect(1) != 0 {
		t.Fatalf("kept: gaps %d effect %d", w.gaps(), w.effect(1))
	}
	fail = false
	w.clk.Advance(time.Hour)
	if _, err := w.d.CatchUpDue(context.Background(), 10); err != nil || w.effect(1) != 1 || w.gaps() != 0 {
		t.Fatalf("%v effect %d gaps %d", err, w.effect(1), w.gaps())
	}
}

// A position is forgotten only because a recheck of it succeeded in the same pass: with the query failing, time alone forgets nothing.
func TestAPositionIsNeverForgottenByTimeAlone(t *testing.T) {
	w := newWorld(t)
	expire(t, w)
	w.recheckErr = errBoom
	for i := 0; i < 30; i++ {
		w.clk.Advance(time.Hour)
		_, _ = w.d.CatchUpDue(context.Background(), 10)
	}
	if w.gaps() != 1 {
		t.Fatal("forgotten without a recheck")
	}
	w.recheckErr = nil
	w.clk.Advance(time.Hour)
	if _, err := w.d.CatchUpDue(context.Background(), 10); err != nil || w.gaps() != 0 || w.m.get("consumer_catchup_abandoned_forgotten_total") != 1 {
		t.Fatalf("%v %d", err, w.gaps())
	}
}

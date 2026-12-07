package events

import (
	"context"
	"testing"
	"time"
)

func wantState(t *testing.T, w *world, tip, cursor Position) {
	t.Helper()
	if s := w.state(); s.Tip != tip || s.Cursor != cursor {
		t.Fatalf("tip %+v cursor %+v, want %+v %+v", s.Tip, s.Cursor, tip, cursor)
	}
}

// Finding 1: unrelayed rows below a recreated tip were skipped. The tip is created once, at the start of the stream, and only a read of Postgres moves it, so
// a first delivery above an unrelayed row, a restart (a new dispatcher over the same store) and a late relay of that row all end with the row handled.
func TestFinding1UnrelayedRowBelowAFirstDeliveryAndARestartIsNotSkipped(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 3, true)
	w.d.hint(context.Background(), "q", w.ws, &PosHint{Position: pos(3), Prev: &PrevHint{Position: pos(2)}})
	if len(w.sigs) != 1 {
		t.Fatal("the first delivery of a stream must raise a catch-up from the start of the stream")
	}
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantState(t, w, Position{}, Position{}) // a blocked pass ends at the tip: the next one reads everything again
	if w.effect(1) != 0 || w.effect(2) != 1 || w.effect(3) != 1 {
		t.Fatal("rows 2 and 3 are handled, 1 has not arrived")
	}
	w.d = &Dispatcher{cfg: w.d.cfg, store: w, deliver: w.handle} // a restart: nothing but the durable state remains
	w.mark(1)
	w.clk.Advance(gapBackoff)
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantState(t, w, pos(3), pos(3))
	if w.effect(1) != 1 {
		t.Fatal("the row below the first delivery was skipped")
	}
}

// Finding 2: an abandoned range kept only a lower bound, so the remainder was never rescanned. The cursor is durable: a call that fails after two pages
// resumes at the second page's end, reaches the rest behind the blocker, and the next pass starts again at the tip (the row relayed meanwhile is found).
func TestFinding2AnAbandonedRangeResumesAtTheDurableCursorAndRescansFromTheTip(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 2500, true)
	var mid catchState
	w.onPage = func(_ Position, call int) error {
		if call == 3 {
			mid = w.state() // what a crash right now would leave behind
			return context.DeadlineExceeded
		}
		return nil
	}
	if _, err := w.catchUp(context.Background()); err == nil {
		t.Fatal("the third page failed")
	}
	if mid.Cursor != pos(2000) || mid.Tip != (Position{}) || !mid.Blocked {
		t.Fatalf("the cursor must be saved after every page: %+v", mid)
	}
	wantState(t, w, Position{}, pos(2000))
	w.onPage = nil
	w.clk.Advance(gapBackoff)
	w.froms = nil
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w.froms[0] != pos(2000) || w.effect(2500) != 1 || w.effect(1500) != 1 {
		t.Fatalf("the call must resume at the cursor: %+v", w.froms)
	}
	wantState(t, w, Position{}, Position{}) // the pass ended behind row 1: the next pass starts again at the tip
	w.mark(1)
	w.clk.Advance(2 * gapBackoff)
	w.froms = nil
	if _, err := w.catchUp(context.Background()); err != nil || w.froms[0] != (Position{}) { // the end of the episode reads from the tip once more
		t.Fatalf("%v %+v", err, w.froms)
	}
	wantState(t, w, pos(2500), pos(2500))
	if w.effect(1) != 1 {
		t.Fatal("row 1 missed")
	}
}

func TestFinding2BAPassOutOfBudgetContinuesAtOnceWithoutBackoff(t *testing.T) {
	old := passBudget
	passBudget = 5 * time.Millisecond
	t.Cleanup(func() { passBudget = old })
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 2500, true)
	w.onPage = func(_ Position, call int) error {
		if call == 1 {
			time.Sleep(30 * time.Millisecond)
		}
		return nil
	}
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := w.state(); s.Cursor != pos(1000) || s.NextAt != 0 {
		t.Fatalf("an unfinished pass keeps its cursor and sets no back-off: %+v", s)
	}
	w.onPage, passBudget = nil, old
	if _, err := w.catchUp(context.Background()); err != nil || w.effect(2500) != 1 {
		t.Fatalf("the next call must continue at once: %v", err)
	}
}

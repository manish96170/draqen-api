package events

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The holder's pass cannot miss a row that became eligible after it read: a caller that found the lease taken makes the holder read once more before it lets go.
func TestHolderReadsAgainForACallerThatFoundTheLeaseTaken(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 3, true)
	w.onRead = func(call int) {
		if call == 1 {
			if n, _ := w.catchUp(context.Background()); n != 0 {
				t.Error("the waiter must not read")
			}
			w.mark(1)
		}
	}
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := w.state(); s.Tip != pos(3) || s.NextAt != 0 || w.effect(1) != 1 || s.Due || len(w.froms) != 2 {
		t.Fatalf("%+v", s)
	}
}

// Finding (round 1, 1): a row relayed more than the inbox window ago and never handled is handled by the first pass, never skipped, and the replay is counted.
func TestFirstPassNeverSkipsARowHoweverOldItWasRelayed(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 3, true)
	w.rows[1].relayedAt = t0.Add(-49 * time.Hour)
	w.add(4, false).relayedAt = t0.Add(-72 * time.Hour)
	w.add(5, true)
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w.effect(1) != 1 || w.effect(2) != 1 || w.effect(5) != 1 || w.state().Tip != pos(3) || w.m.get("consumer_catchup_bootstrap_replayed_total") != 4 {
		t.Fatalf("%+v", w.state())
	}
}

func TestAPermanentFailureDoesNotHoldTheStreamBack(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 3, true)
	w.d.deliver = func(ctx context.Context, q string, ws uuid.UUID, k string, p []byte) error {
		if err := w.handle(ctx, q, ws, k, p); err != nil || w.effect(2) == 1 && w.effect(3) == 0 {
			return permanent("no consumer")
		}
		return nil
	}
	if _, err := w.catchUp(context.Background()); err != nil || w.state().Tip != pos(3) || w.m.get("consumer_catchup_permanent_total") == 0 {
		t.Fatalf("%v %+v", err, w.state())
	}
}

func TestHintSignalsOnlyAboveTheVerifiedTipAndOutsideTheBackoff(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 6, true)
	h := func(n, prev int) {
		w.d.hint(context.Background(), "q", w.ws, &PosHint{Position: pos(n), Prev: &PrevHint{Position: pos(prev)}})
	}
	h(2, 1)
	if len(w.sigs) != 1 {
		t.Fatal("a stream seen for the first time is read from its start")
	}
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	h(3, 2)
	h(6, 5)
	if len(w.sigs) != 1 {
		t.Fatal("rows at or below the verified tip raise nothing")
	}
	w.addMany(7, 9, true)
	h(9, 7)
	h(8, 7)
	if len(w.sigs) != 3 {
		t.Fatalf("%d signals", len(w.sigs))
	}
	h(7, 6)
	if len(w.sigs) != 3 {
		t.Fatalf("a delivery whose predecessor is the tip raises nothing: %d", len(w.sigs))
	}
	w.mu.Lock()
	w.states[w.key()].NextAt = w.clk.Now().Add(time.Second).UnixMicro()
	w.mu.Unlock()
	h(9, 8)
	if len(w.sigs) != 3 {
		t.Fatal("no signal inside the back-off")
	}
	w.d.cfg.OnCatchUp, w.d.store = nil, nil
	h(9, 8) // no hook: the hint touches no store (a nil store would panic)
}

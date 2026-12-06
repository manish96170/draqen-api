//go:build dbtest

package eventqueue_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Gap: the transport acknowledged an event and never delivered it. The next event names it as its predecessor, the consumer has not seen it, so the
// dispatcher raises a catch-up signal after handling the delivery; the pull from Postgres hands the missing event to the handler. Every event once.
func TestGapTriggersACatchUpFromPostgres(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 5, "events-index")
	ids := e.ids(t, ws)
	f, m := newFifo(), &metrics{}
	f.lose = func(d string) bool { return d == ws.String()+":"+ids[2].String()+":events-index" }
	if n, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil || n != 5 || len(f.delivered()) != 4 {
		t.Fatalf("%d %v %d", n, err, len(f.delivered()))
	}
	c := &qprobe{probe{name: "c"}, "events-index"}
	var d *events.Dispatcher
	var signals []events.CatchUpSignal
	d = ackDispatcher(t, e, func(ctx context.Context, s events.CatchUpSignal) {
		signals = append(signals, s)
		if _, err := d.CatchUp(ctx, s); err != nil {
			t.Error(err)
		}
	}, m, c)
	feed(t, d, f.delivered())
	if len(signals) != 1 || signals[0].Reason != events.ReasonGap || signals[0].From.SyncID != 2 || signals[0].To.SyncID != 4 {
		t.Fatalf("%+v", signals)
	}
	for _, id := range ids {
		if c.seen[id.String()] != 1 {
			t.Fatalf("event %s handled %d times", id, c.seen[id.String()])
		}
	}
	if m.get("consumer_catchup_needed_total") != 1 {
		t.Fatal("the signal must be counted")
	}
}

// Reorder: the transport delivers 4 before 3. Nothing is dropped; the gap seen at 4 pulls 3 from Postgres, the late arrival of 3 is a duplicate
// (inbox, by event id) and raises a reorder signal, whose pull finds nothing new. The handler sees each event once.
func TestReorderTriggersACatchUpAndNothingIsDropped(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 5, "events-index")
	ids := e.ids(t, ws)
	f := newFifo()
	if _, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	out := f.delivered()
	out[2], out[3] = out[3], out[2]
	c := &qprobe{probe{name: "c"}, "events-index"}
	var d *events.Dispatcher
	var reasons []string
	d = ackDispatcher(t, e, func(ctx context.Context, s events.CatchUpSignal) {
		reasons = append(reasons, s.Reason)
		if _, err := d.CatchUp(ctx, s); err != nil {
			t.Error(err)
		}
	}, nil, c)
	feed(t, d, out)
	if len(reasons) != 2 || reasons[0] != events.ReasonGap || reasons[1] != events.ReasonReorder {
		t.Fatalf("%v", reasons)
	}
	for _, id := range ids {
		if c.seen[id.String()] != 1 {
			t.Fatalf("event %s handled %d times", id, c.seen[id.String()])
		}
	}
	if got := c.order(); len(got) != 5 || got[2] != ids[3] || got[3] != ids[2] {
		t.Fatalf("handled order %v (3 was handled by the catch-up right after 4)", got)
	}
}

// The inbox dedupes by event id and never looks at the position: an event with a lower position than one already handled is handled, a redelivery
// of a handled event is not, and a message carrying no position at all (the Postgres queue path) behaves the same.
func TestInboxDedupesByEventIDAndNeverDropsByPosition(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 3, "events-index")
	ids := e.ids(t, ws)
	c := &qprobe{probe{name: "c"}, "events-index"}
	d := ackDispatcher(t, e, nil, nil, c)
	send := func(sync int, withPos bool) {
		id, payload := refOf(t, e, sync, ws)
		if withPos {
			var m map[string]any
			_ = json.Unmarshal(payload, &m)
			m["pos"] = map[string]any{"sync_id": sync, "seq": 0, "micros": sync}
			payload, _ = json.Marshal(m)
		}
		if id != ids[sync-1] {
			t.Fatal("seed order")
		}
		if err := d.Deliver(context.Background(), "events-index", ws, events.DispatchKind, payload); err != nil {
			t.Fatal(err)
		}
	}
	send(3, true)
	send(1, true)  // lower position, later: handled
	send(3, true)  // same event again: duplicate
	send(1, false) // same event without a position: duplicate
	send(2, false) // never seen, no position: handled
	if c.seen[ids[0].String()] != 1 || c.seen[ids[1].String()] != 1 || c.seen[ids[2].String()] != 1 {
		t.Fatalf("%v", c.seen)
	}
}

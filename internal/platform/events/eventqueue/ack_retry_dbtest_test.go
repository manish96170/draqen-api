//go:build dbtest

package eventqueue_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// A gap seen while the missing event is still in flight (acknowledged by the transport, not yet marked by the acknowledging transaction) is not
// forgotten: the first catch-up finds nothing, the watch keeps the gap open, and a later in-order delivery after the back-off triggers the catch-up
// again, which now finds the marked row and hands the missing event to the handler.
func TestACatchUpThatFindsNothingIsRetriedOnALaterDelivery(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 5, "events-index")
	ids := e.ids(t, ws)
	f, m := newFifo(), &metrics{}
	f.lose = func(d string) bool { return d == ws.String()+":"+ids[2].String()+":events-index" }
	if n, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil || n != 5 {
		t.Fatalf("%d %v", n, err)
	}
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = NULL WHERE sync_id = 3"); err != nil { // 3 is still in flight
		t.Fatal(err)
	}
	clk := clock.Fake(time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC))
	c := &qprobe{probe{name: "c"}, "events-index"}
	var d *events.Dispatcher
	d = ackDispatcherAt(t, e, clk, func(ctx context.Context, s events.CatchUpSignal) {
		if _, err := d.CatchUp(ctx, s); err != nil {
			t.Error(err)
		}
	}, m, c)
	out := f.delivered() // 1, 2, 4, 5
	feed(t, d, out[:3])
	if c.seen[ids[2].String()] != 0 || m.get("consumer_catchup_needed_total") != 1 {
		t.Fatalf("signals %v: nothing can be found while 3 is unmarked", m.get("consumer_catchup_needed_total"))
	}
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = now() WHERE sync_id = 3"); err != nil { // the acknowledging transaction commits
		t.Fatal(err)
	}
	feed(t, d, out[3:4]) // event 5, in order behind 4, inside the back-off: no new signal
	if m.get("consumer_catchup_needed_total") != 1 {
		t.Fatal("inside the back-off the open gap is not signalled again")
	}
	clk.Advance(5 * time.Second)
	feed(t, d, out[3:4]) // the same message redelivered after the back-off
	if m.get("consumer_catchup_needed_total") != 2 || c.seen[ids[2].String()] != 1 {
		t.Fatalf("the open gap must trigger a catch-up that finds 3: signals %v, seen %v", m.get("consumer_catchup_needed_total"), c.seen)
	}
	for _, id := range ids {
		if c.seen[id.String()] != 1 {
			t.Fatalf("event %s handled %d times", id, c.seen[id.String()])
		}
	}
	feed(t, d, out[3:4])
	clk.Advance(time.Hour)
	feed(t, d, out[3:4])
	if m.get("consumer_catchup_needed_total") != 2 || m.get("consumer_catchup_unresolved_total") != 0 {
		t.Fatal("the closed gap is not signalled again")
	}
}

// The lower bound of an open gap survives later deliveries. Events 1 and 3 arrive (2 is in flight and unmarked, the first catch-up finds nothing); event 4
// comes from the next relay batch of the same group and carries no predecessor. It must not move the bound: when row 2 is marked, the retry starts at 1 and
// the handler sees 1, 2, 3 and 4 once each.
func TestAGapKeepsItsLowerBoundWhenALaterBatchHasNoPrev(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 4, "events-rules")
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET ordering_key = 'issue:shared'"); err != nil {
		t.Fatal(err)
	}
	ids := e.ids(t, ws)
	f, m := newFifo(), &metrics{}
	f.lose = func(d string) bool { return d == ws.String()+":"+ids[1].String()+":events-rules" }
	if n, err := ackRelayN(t, e.open(t), f, nil, 3).Sweep(context.Background(), 0); err != nil || n != 4 {
		t.Fatalf("%d %v", n, err)
	}
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = NULL WHERE sync_id = 2"); err != nil {
		t.Fatal(err)
	}
	out := f.delivered() // 1, 3, 4
	if len(out) != 3 {
		t.Fatalf("%d deliveries", len(out))
	}
	clk := clock.Fake(time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC))
	c := &qprobe{probe{name: "c"}, "events-rules"}
	var d *events.Dispatcher
	var sigs []events.CatchUpSignal
	d = ackDispatcherAt(t, e, clk, func(ctx context.Context, s events.CatchUpSignal) {
		sigs = append(sigs, s)
		if _, err := d.CatchUp(ctx, s); err != nil {
			t.Error(err)
		}
	}, m, c)
	feed(t, d, out) // 1; 3 opens the gap and finds nothing; 4 has no prev and is held behind the gap
	if len(sigs) != 1 || c.seen[ids[1].String()] != 0 {
		t.Fatalf("%+v", sigs)
	}
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = now() WHERE sync_id = 2"); err != nil {
		t.Fatal(err)
	}
	clk.Advance(5 * time.Second)
	feed(t, d, out[2:]) // event 4 again: the retry
	if len(sigs) != 2 || sigs[1].From.SyncID != 1 || sigs[1].To.SyncID != 4 {
		t.Fatalf("the retry must start at the last contiguous event: %+v", sigs)
	}
	for _, id := range ids {
		if c.seen[id.String()] != 1 {
			t.Fatalf("event %s handled %d times", id, c.seen[id.String()])
		}
	}
}

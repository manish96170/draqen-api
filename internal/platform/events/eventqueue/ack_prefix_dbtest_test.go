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

// Deliveries 1, 3, 5 and 7 open gaps at 2, 4 and 6. Rows 4 and 6 are marked and a catch-up recovers them, row 2 is still in flight (unmarked): the tip, which
// is the lower bound of the earliest gap, must not move to 7, so after row 2 is marked a later retry still starts at 1, handles 2, and the handler sees
// 1 to 7 exactly once each.
func TestTheEarliestOpenGapKeepsTheCatchUpLowerBound(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 7, "events-index")
	ids := e.ids(t, ws)
	f, m := newFifo(), &metrics{}
	lost := map[string]bool{}
	for _, n := range []int{1, 3, 5} {
		lost[ws.String()+":"+ids[n].String()+":events-index"] = true
	}
	f.lose = func(d string) bool { return lost[d] }
	if n, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil || n != 7 {
		t.Fatalf("%d %v", n, err)
	}
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = NULL WHERE sync_id = 2"); err != nil {
		t.Fatal(err)
	}
	out := f.delivered()
	if len(out) != 4 {
		t.Fatalf("%d deliveries", len(out))
	}
	clk := clock.Fake(time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC))
	c := &qprobe{probe{name: "c"}, "events-index"}
	var d *events.Dispatcher
	var sigs []events.CatchUpSignal
	d = ackDispatcherAt(t, e, clk, func(ctx context.Context, s events.CatchUpSignal) {
		sigs = append(sigs, s)
		if _, err := d.CatchUp(ctx, s); err != nil {
			t.Error(err)
		}
	}, m, c)
	feed(t, d, out) // 1, 3, 5, 7: the gap at 2 is signalled once (the others wait inside the back-off), the catch-up finds nothing
	if len(sigs) != 1 || c.seen[ids[1].String()] != 0 || c.seen[ids[3].String()] != 0 {
		t.Fatalf("%+v", sigs)
	}
	clk.Advance(10 * time.Second)
	feed(t, d, out[3:]) // 7 again: the retry recovers 4 and 6, 2 is still missing
	if len(sigs) != 2 || sigs[1].From.SyncID != 1 || c.seen[ids[3].String()] != 1 || c.seen[ids[5].String()] != 1 || c.seen[ids[1].String()] != 0 {
		t.Fatalf("the lower bound must stay at the earliest gap: %+v", sigs)
	}
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = now() WHERE sync_id = 2"); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	feed(t, d, out[3:])
	if len(sigs) != 3 || sigs[2].From.SyncID != 1 || sigs[2].To.SyncID != 7 {
		t.Fatalf("the retry after row 2 was marked must start at 1: %+v", sigs)
	}
	for _, id := range ids {
		if c.seen[id.String()] != 1 {
			t.Fatalf("event %s handled %d times", id, c.seen[id.String()])
		}
	}
	clk.Advance(time.Hour)
	feed(t, d, out[3:])
	if len(sigs) != 3 || m.get("consumer_catchup_unresolved_total") != 0 {
		t.Fatal("once 2 is handled the gaps are closed")
	}
}

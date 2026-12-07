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

// Reviewer repro: an events-index event at position 1, 5,000 rows routed only to another queue, an events-index event 5002 that was relayed and lost by the
// transport, and 5003 delivered. The catch-up filters by queue in SQL before its page limit, so it reaches 5002 in one call (it used to page through
// the 5,000 other rows from position 1 and give up after the page budget).
func TestSparseQueueBehindManyOtherQueueRowsIsCaughtUp(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 1, "events-index")
	seed(t, e.admin, ws, 2, 5000, "events-rules")
	seed(t, e.admin, ws, 5002, 2, "events-index")
	ids := e.ids(t, ws)
	f := newFifo()
	f.lose = func(d string) bool { return d == ws.String()+":"+ids[5001].String()+":events-index" }
	if n, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil || n != 5003 {
		t.Fatalf("%d %v", n, err)
	}
	var index []delivery
	for _, x := range f.delivered() {
		if x.queue == "events-index" {
			index = append(index, x)
		}
	}
	if len(index) != 2 {
		t.Fatalf("%d events-index deliveries", len(index))
	}
	clk := clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	c, m := &qprobe{probe{name: "c"}, "events-index"}, &metrics{}
	var d *events.Dispatcher
	calls := 0
	d = ackDispatcherAt(t, e, clk, func(ctx context.Context, s events.CatchUpSignal) {
		calls++
		if _, err := d.CatchUp(ctx, s); err != nil {
			t.Error(err)
		}
	}, m, c)
	feed(t, d, index)
	if len(c.seen) != 3 || m.get("consumer_catchup_permanent_total") != 0 {
		t.Fatalf("rows of other queues must never be read or fed: %d events handled", len(c.seen))
	}
	if calls != 1 || c.seen[ids[5001].String()] != 1 || c.seen[ids[5002].String()] != 1 || c.seen[ids[0].String()] != 1 {
		t.Fatalf("calls %d, seen %v", calls, c.seen)
	}
	clk.Advance(time.Hour)
	feed(t, d, index[1:])
	if calls != 1 || m.get("consumer_catchup_unresolved_total") != 0 {
		t.Fatal("the gap is closed: nothing is retried")
	}
}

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

// Reviewer repro: created_at says nothing about a row's neighbours. Positions 1 and 3 are current, position 2 is a time-keyed event (issue_sla.breached) that
// carries a 72 hour old timestamp. It is relayed and lost by the transport; 1 and 3 are delivered. The catch-up reads by workspace and position only, so it
// finds 2 and hands it to the handler; the tip never passes a position the read could not have seen.
func TestATimeKeyedEventWithAnOldCreatedAtIsCaughtUp(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 3, "events-index")
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET created_at = now() - interval '72 hours' WHERE sync_id = 2"); err != nil {
		t.Fatal(err)
	}
	ids := e.ids(t, ws)
	f := newFifo()
	f.lose = func(d string) bool { return d == ws.String()+":"+ids[1].String()+":events-index" }
	if n, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil || n != 3 {
		t.Fatalf("%d %v", n, err)
	}
	out := f.delivered() // 1 and 3
	if len(out) != 2 {
		t.Fatalf("%d deliveries", len(out))
	}
	clk := clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	c := &qprobe{probe{name: "c"}, "events-index"}
	var d *events.Dispatcher
	calls := 0
	d = ackDispatcherAt(t, e, clk, func(ctx context.Context, s events.CatchUpSignal) {
		calls++
		if _, err := d.CatchUp(ctx, s); err != nil {
			t.Error(err)
		}
	}, nil, c)
	feed(t, d, out)
	if calls != 1 {
		t.Fatalf("%d catch-ups", calls)
	}
	for _, id := range ids {
		if c.seen[id.String()] != 1 {
			t.Fatalf("event %s handled %d times", id, c.seen[id.String()])
		}
	}
}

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

// Round 4 on PostgreSQL: 150 unrelayed rows (more than a pass remembers) below 1450 healthy rows, and a pass budget of one page (1000 rows). Every call moves the cursor
// forward, the healthy rows behind the unrelayed ones are handled, the expiry clock runs, and after the hour the first 100 positions are recorded as abandoned and the
// other 50 counted as overflow. (The pass used to restart at the tip every call and read the same page for ever.)
func TestMoreUnrelayedRowsThanRememberedNeverStopTheCursorOnPostgres(t *testing.T) {
	e := startPG(t)
	ws, f, m := uuid.New(), newFifo(), &metrics{}
	start := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	clk := clock.Fake(start)
	relayAll(t, e, f, ws, 1600)
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = NULL WHERE sync_id <= 150"); err != nil {
		t.Fatal(err)
	}
	c := &qprobe{probe{name: "c"}, "events-index"}
	d, err := events.NewDispatcher(events.DispatcherConfig{DB: e.open(t), Registry: sealed(t, c), Clock: clk, Metrics: m, PassBudget: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	sig := events.CatchUpSignal{Queue: "events-index", Workspace: ws}
	if _, err := d.CatchUp(context.Background(), sig); err != nil { // rows 1-1000: the cursor moves to the end of the page
		t.Fatal(err)
	}
	if tip, cur, _, _ := e.catchState(t, ws); tip != 0 || cur != 1000 {
		t.Fatalf("tip %d cursor %d", tip, cur)
	}
	if _, err := d.CatchUp(context.Background(), sig); err != nil { // rows 1001-1600 and the end of the stream: the pass ends behind the unrelayed rows
		t.Fatal(err)
	}
	if len(c.seen) != 1450 {
		t.Fatalf("%d healthy rows handled, want 1450", len(c.seen))
	}
	var since int64
	if err := e.admin.QueryRow(context.Background(), `SELECT coalesce((last_relayed_ref->>'gap_since')::bigint, 0) FROM outbox_relay_state WHERE relay_name = 'catchup:events-index:' || $1::text`, ws).Scan(&since); err != nil || since == 0 {
		t.Fatalf("the expiry clock must run: %d %v", since, err)
	}
	clk.Advance(61 * time.Minute)
	for i := 0; i < 2; i++ { // the pass that ends behind the unrelayed rows after the hour: two pages
		if _, err := d.CatchUp(context.Background(), sig); err != nil {
			t.Fatal(err)
		}
	}
	var gaps int
	if err := e.admin.QueryRow(context.Background(), `SELECT coalesce(jsonb_array_length(last_relayed_ref->'gaps'), 0) FROM outbox_relay_state WHERE relay_name = 'catchup:events-index:' || $1::text`, ws).Scan(&gaps); err != nil {
		t.Fatal(err)
	}
	if tip, _, _, _ := e.catchState(t, ws); tip != 1600 || gaps != 100 || m.get("consumer_catchup_abandoned_overflow_total") != 50 {
		t.Fatalf("tip %d, gaps %d, overflow %v", tip, gaps, m.get("consumer_catchup_abandoned_overflow_total"))
	}
}

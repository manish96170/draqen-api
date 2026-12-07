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

func (e env) gapCount(t *testing.T, ws uuid.UUID) (n int) {
	t.Helper()
	if err := e.admin.QueryRow(context.Background(), `SELECT coalesce(jsonb_array_length(last_relayed_ref->'gaps'), 0) FROM outbox_relay_state WHERE relay_name = 'catchup:events-index:' || $1::text`, ws).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Round 5 on PostgreSQL: 110 unrelayed rows (ten more than a pass remembers), one relayed row whose handler fails for ever, 20 healthy rows. The healthy rows are
// handled by the first pass, the ten rows relayed later are found, the hour clock runs, and the expiry records 100 abandoned positions and counts the failing row as
// overflow; 25 hours later the recheck of the abandoned positions ends.
func TestAPoisonRowAndOverflowedBlockersNeverHoldTheStreamBackOnPostgres(t *testing.T) {
	e := startPG(t)
	ws, f, m := uuid.New(), newFifo(), &metrics{}
	clk := clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	relayAll(t, e, f, ws, 131)
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = NULL WHERE sync_id <= 110"); err != nil {
		t.Fatal(err)
	}
	ids := e.ids(t, ws)
	c := &failProbe{&qprobe{probe{name: "c"}, "events-index"}, ids[110]}
	d := ackDispatcherAt(t, e, clk, nil, m, c)
	sig := events.CatchUpSignal{Queue: "events-index", Workspace: ws}
	if _, err := d.CatchUp(context.Background(), sig); err == nil {
		t.Fatal("the failing row fails the pass")
	}
	e.seenOnce(t, c.qprobe, ws, 112, 120, 131)
	if tip, _, _, _ := e.catchState(t, ws); tip != 0 {
		t.Fatalf("tip %d", tip)
	}
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = now() WHERE sync_id BETWEEN 101 AND 110"); err != nil {
		t.Fatal(err)
	}
	clk.Advance(61 * time.Minute)
	_, _ = d.CatchUpDue(context.Background(), 10)
	e.seenOnce(t, c.qprobe, ws, 101, 105, 110)
	if tip, _, _, _ := e.catchState(t, ws); tip != 131 || e.gapCount(t, ws) != 100 || m.get("consumer_catchup_abandoned_overflow_total") != 1 || m.get("consumer_catchup_unresolved_total") != 1 {
		t.Fatalf("tip %d, gaps %d, overflow %v", tip, e.gapCount(t, ws), m.get("consumer_catchup_abandoned_overflow_total"))
	}
	clk.Advance(25 * time.Hour)
	_, _ = d.CatchUpDue(context.Background(), 10)
	if e.gapCount(t, ws) != 0 || m.get("consumer_catchup_abandoned_forgotten_total") != 100 {
		t.Fatalf("gaps %d", e.gapCount(t, ws))
	}
}

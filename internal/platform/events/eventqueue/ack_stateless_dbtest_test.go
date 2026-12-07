//go:build dbtest

package eventqueue_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// selfCatching is a consumer process whose OnCatchUp runs the catch-up at once. Two of them over one database are two processes: nothing but the
// durable state of the stream (outbox_relay_state, one row per stream) is shared.
func selfCatching(t *testing.T, e env, clk clock.Clock, m *metrics, c events.Consumer) *events.Dispatcher {
	t.Helper()
	var d *events.Dispatcher
	d = ackDispatcherAt(t, e, clk, func(ctx context.Context, s events.CatchUpSignal) {
		if _, err := d.CatchUp(ctx, s); err != nil {
			t.Error(err)
		}
	}, m, c)
	return d
}

func (e env) catchState(t *testing.T, ws uuid.UUID) (tip, cursor int64, token string, nextAt int64) {
	t.Helper()
	err := e.admin.QueryRow(context.Background(), `SELECT coalesce((last_relayed_ref->'tip'->>'sync_id')::bigint, 0), coalesce((last_relayed_ref->'cursor'->>'sync_id')::bigint, 0),
 coalesce(last_relayed_ref->>'token', ''), coalesce((last_relayed_ref->>'next_at')::bigint, 0) FROM outbox_relay_state WHERE relay_name = 'catchup:events-index:' || $1::text`, ws).Scan(&tip, &cursor, &token, &nextAt)
	if err != nil {
		t.Fatal(err)
	}
	return tip, cursor, token, nextAt
}

func (e env) unmark(t *testing.T, sync int, on bool) {
	t.Helper()
	sql := "UPDATE outbox SET relayed_at = NULL WHERE sync_id = $1"
	if on {
		sql = "UPDATE outbox SET relayed_at = now() WHERE sync_id = $1"
	}
	if _, err := e.admin.Exec(context.Background(), sql, sync); err != nil {
		t.Fatal(err)
	}
}

func (e env) seenOnce(t *testing.T, c *qprobe, ws uuid.UUID, ns ...int) {
	t.Helper()
	ids := e.ids(t, ws)
	for _, n := range ns {
		if c.seen[ids[n-1].String()] != 1 {
			t.Fatalf("event %d handled %d times", n, c.seen[ids[n-1].String()])
		}
	}
}

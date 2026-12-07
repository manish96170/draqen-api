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

func (e env) stateJSON(t *testing.T, ws uuid.UUID, path string) (v string) {
	t.Helper()
	if err := e.admin.QueryRow(context.Background(), `SELECT coalesce(last_relayed_ref #>> $2::text[], '') FROM outbox_relay_state WHERE relay_name = 'catchup:events-index:' || $1::text`, ws, "{"+path+"}").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Round 6, finding 2 on PostgreSQL: a handler that fails for every row ends each pass after five failures, and the one hour clock runs from the first pass.
func TestAFailureStreakStartsTheClockOnPostgres(t *testing.T) {
	e := startPG(t)
	ws, f, clk := uuid.New(), newFifo(), clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	relayAll(t, e, f, ws, 30)
	c := &qprobe{probe{name: "c", fail: errBoom}, "events-index"}
	d := ackDispatcherAt(t, e, clk, nil, nil, c)
	if _, err := d.CatchUp(context.Background(), events.CatchUpSignal{Queue: "events-index", Workspace: ws}); err == nil {
		t.Fatal("the pass fails")
	}
	if e.stateJSON(t, ws, "gap_since") == "" {
		t.Fatal("the clock must run from the first failing pass")
	}
}

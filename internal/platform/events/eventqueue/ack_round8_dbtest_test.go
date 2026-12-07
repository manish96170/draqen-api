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

// lateCommit inserts a relayed row at (sync 25, seq 1): below positions an earlier pass has gone past, which the commit order forbids and the catch-up must still find.
func (e env) lateCommit(t *testing.T, ws uuid.UUID) {
	t.Helper()
	if _, err := e.admin.Exec(context.Background(), `WITH n AS (SELECT gen_random_uuid() id) INSERT INTO outbox (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key, relayed_at)
 SELECT n.id, o.created_at, o.workspace_id, 25, 1, o.type, o.entity_type, n.id, o.ordering_key, o.topics, jsonb_set(o.envelope, '{id}', to_jsonb(n.id::text)), 'late', now() FROM outbox o, n WHERE o.sync_id = 25 AND o.workspace_id = $1`, ws); err != nil {
		t.Fatal(err)
	}
}

// Round 8 on PostgreSQL: a blocked pass ends at the tip (cursor = tip, nothing pending), and a row that committed below the positions it went past is handled by the very next
// pass, with the other rows delivered again (one effect each).
func TestALateCommitAfterABlockedPassIsHandledByTheNextPassOnPostgres(t *testing.T) {
	e := startPG(t)
	ws, f, clk := uuid.New(), newFifo(), clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	relayAll(t, e, f, ws, 50)
	e.unmark(t, 10, false)
	c := &qprobe{probe{name: "c"}, "events-index"}
	d := selfCatching(t, e, clk, nil, c)
	sig := events.CatchUpSignal{Queue: "events-index", Workspace: ws}
	if _, err := d.CatchUp(context.Background(), sig); err != nil {
		t.Fatal(err)
	}
	if tip, cur, _, _ := e.catchState(t, ws); tip != 9 || cur != 9 || e.stateJSON(t, ws, "pend,0,sync_id") != "" {
		t.Fatalf("a blocked pass ends at the tip: tip %d cursor %d", tip, cur)
	}
	e.lateCommit(t, ws)
	clk.Advance(time.Minute)
	if _, err := d.CatchUp(context.Background(), sig); err != nil {
		t.Fatal(err)
	}
	if len(c.seen) != 50 { // 49 rows and the late one
		t.Fatalf("%d handled", len(c.seen))
	}
}

// A pass that spans calls (one page per call) and whose pending rows are all relayed by the next call: the call settles them at its start, does not move the tip to the old
// cursor, and goes on from the tip, which finds a row that committed late below it.
func TestSettlingTheLastPendingRowAtTheStartGoesOnFromTheTipOnPostgres(t *testing.T) {
	e := startPG(t)
	ws, f, clk := uuid.New(), newFifo(), clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	relayAll(t, e, f, ws, 1100)
	e.unmark(t, 10, false)
	c := &qprobe{probe{name: "c"}, "events-index"}
	d, err := events.NewDispatcher(events.DispatcherConfig{DB: e.open(t), Registry: sealed(t, c), Clock: clk, PassBudget: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	sig := events.CatchUpSignal{Queue: "events-index", Workspace: ws}
	if _, err := d.CatchUp(context.Background(), sig); err != nil { // page 1: rows 1-1000, row 10 pending
		t.Fatal(err)
	}
	if tip, cur, _, _ := e.catchState(t, ws); tip != 9 || cur != 1000 {
		t.Fatalf("tip %d cursor %d", tip, cur)
	}
	e.unmark(t, 10, true)
	e.lateCommit(t, ws)
	if _, err := d.CatchUp(context.Background(), sig); err != nil { // settles row 10, goes on from the tip: rows 10-1009
		t.Fatal(err)
	}
	for i := 0; i < 3 && len(c.seen) < 1101; i++ {
		if _, err := d.CatchUp(context.Background(), sig); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.seen) != 1101 {
		t.Fatalf("%d handled, want 1100 and the late row", len(c.seen))
	}
}

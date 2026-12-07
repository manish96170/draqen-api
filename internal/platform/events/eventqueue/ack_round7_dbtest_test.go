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

// lateCommit inserts a relayed row at (sync 25, seq 1): below the cursor of a pass that has gone by, which the commit order forbids and the catch-up must still find.
func (e env) lateCommit(t *testing.T, ws uuid.UUID) {
	t.Helper()
	if _, err := e.admin.Exec(context.Background(), `WITH n AS (SELECT gen_random_uuid() id) INSERT INTO outbox (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key, relayed_at)
 SELECT n.id, o.created_at, o.workspace_id, 25, 1, o.type, o.entity_type, n.id, o.ordering_key, o.topics, jsonb_set(o.envelope, '{id}', to_jsonb(n.id::text)), 'late', now() FROM outbox o, n WHERE o.sync_id = 25 AND o.workspace_id = $1`, ws); err != nil {
		t.Fatal(err)
	}
}

// Round 7, finding 2 on PostgreSQL: a row that commits below the cursor while a blocker is pending is not looked for by the passes that go on from the kept cursor, and is
// found by the first pass that starts again at the tip (at the latest fullEvery later); settling the blocker from a kept cursor also reads from the tip first.
func TestALateCommitBelowTheCursorIsFoundOnPostgres(t *testing.T) {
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
	e.lateCommit(t, ws)
	clk.Advance(time.Minute)
	if _, err := d.CatchUp(context.Background(), sig); err != nil {
		t.Fatal(err)
	}
	if len(c.seen) != 49 {
		t.Fatalf("inside the bound the late row is not looked for: %d handled", len(c.seen))
	}
	found := false
	for i := 0; i < 6 && !found; i++ {
		clk.Advance(3 * time.Minute)
		if _, err := d.CatchUp(context.Background(), sig); err != nil {
			t.Fatal(err)
		}
		found = len(c.seen) == 50
	}
	if !found {
		t.Fatalf("the late row was not found: %d handled", len(c.seen))
	}
}

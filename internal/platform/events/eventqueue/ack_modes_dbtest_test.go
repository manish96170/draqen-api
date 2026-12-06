//go:build dbtest

package eventqueue_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// Mixed relay modes exclude each other per scope. The fenced (SQS) relay claims row 1 and is blocked in its send; a Postgres-mode relay then runs, and
// again after a row 2 arrives. It must neither send nor mark either row. After the SQS relay acknowledges, both rows are delivered once.
func TestAnOlderModeRelayCannotMarkRowsAFencedRelayHasClaimed(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 1, "events-index")
	f := newFifo()
	release := make(chan struct{})
	f.hold, f.inCall = release, make(chan struct{})
	a := ackRelay(t, e.open(t), f, nil)
	aErr := make(chan error, 1)
	go func() { _, err := a.Sweep(context.Background(), 0); aErr <- err }()
	<-f.inCall
	pub := &recPub{}
	pg := newRelayDB(t, e.open(t), pub, nil)
	for i := 0; i < 2; i++ {
		if n, err := pg.Sweep(context.Background(), 0); err != nil || n != 0 {
			t.Fatalf("the other mode relayed %d rows of a claimed scope: %v", n, err)
		}
		if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NOT NULL") != 0 || pub.n() != 0 {
			t.Fatalf("round %d: rows were marked or published by the other mode", i)
		}
		if i == 0 {
			seed(t, e.admin, ws, 2, 1, "events-index") // a newly inserted row 2
		}
	}
	close(release)
	if err := <-aErr; err != nil {
		t.Fatal(err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL") != 0 || len(f.delivered()) != 2 || pub.n() != 0 {
		t.Fatalf("both rows must be relayed by the SQS relay: %d deliveries, %d by the other mode", len(f.delivered()), pub.n())
	}
}

// The other direction: while a relay of another mode holds the scope's advisory lock (it is sending and marking), the fenced relay claims nothing.
func TestAFencedRelayStaysOutWhileAnotherModeHoldsTheScope(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 2, "events-index")
	ctx := context.Background()
	tx, err := e.admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('outbox-relay:' || $1::text, 0))", ws.String()); err != nil {
		t.Fatal(err)
	}
	f := newFifo()
	r := ackRelay(t, e.open(t), f, nil)
	if n, err := r.Sweep(ctx, 0); err != nil || n != 0 || f.callCount() != 0 {
		t.Fatalf("relayed %d, calls %d, %v", n, f.callCount(), err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox_relay_state WHERE relay_name LIKE 'fence:%' AND leader_id IS NOT NULL") != 0 {
		t.Fatal("no lease may be written while the scope is held")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := r.Sweep(ctx, 0); err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
}

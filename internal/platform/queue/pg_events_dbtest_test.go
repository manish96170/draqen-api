//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func outboxCount(t *testing.T, admin *pgx.Conn, typ string) (n int) {
	t.Helper()
	if err := admin.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE type = $1`, typ).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func failOnce(f *atomic.Bool) func(context.Context, db.Tx, queue.Life) error {
	return func(_ context.Context, _ db.Tx, l queue.Life) error {
		if l.Event == "dead" && f.Load() {
			return errors.New("injected failure after the events were staged")
		}
		return nil
	}
}

func runDead(t *testing.T, q *queue.PG, ctx context.Context) {
	t.Helper()
	go q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return queue.Permanent(errors.New("nope")) }, queue.SubOpts{})
}

// A failure after the events were staged (the crash window of the old design) leaves neither state nor event; the retry commits both.
func TestStateAndEventsCommitTogether(t *testing.T) {
	admin, app, sys := startPG(t)
	var fail atomic.Bool
	fail.Store(true)
	q := queue.NewPostgresWith(openDB(t, app, sys), newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1, OnLife: failOnce(&fail)})
	if err := q.Publish(context.Background(), msg("jobs-bulk", "test.loud", uuid.New(), `{}`)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDead(t, q, ctx)
	eventually(t, "job.started written with the load", func() bool { return outboxCount(t, admin, "job.started") == 1 })
	time.Sleep(300 * time.Millisecond)
	if count(t, admin, "state = 'dead'") != 0 || outboxCount(t, admin, "system.dlq_message_received") != 0 || outboxCount(t, admin, "job.failed") != 0 {
		t.Fatal("state or event committed alone")
	}
	if count(t, admin, "state = 'running'") != 1 {
		t.Fatal("the row should stay running (fenced) until the reaper or a retry")
	}
}

// Events refused by the database (outbox insert denied) leave the row running; once fixed, the reaper moves the expired row and writes its
// events in the same transaction, once.
func TestOutboxFailureIsReconciledByTheReaper(t *testing.T) {
	admin, app, sys := startPG(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clk := newClock()
	q := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	if err := q.Publish(ctx, msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `UPDATE jobs SET max_attempts = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `REVOKE INSERT ON outbox FROM draqen_app`); err != nil {
		t.Fatal(err)
	}
	sctx, scancel := context.WithCancel(ctx)
	runDead(t, q, sctx)
	eventually(t, "claimed", func() bool { return count(t, admin, "attempts = 1") == 1 })
	time.Sleep(300 * time.Millisecond)
	scancel()
	if count(t, admin, "state = 'running'") != 1 || outboxCount(t, admin, "system.dlq_message_received") != 0 {
		t.Fatal("a refused outbox insert must leave the row running with no event")
	}
	if _, err := admin.Exec(ctx, `GRANT INSERT ON outbox TO draqen_app`); err != nil {
		t.Fatal(err)
	}
	clk.Advance(10 * time.Minute)
	for i := 0; i < 2; i++ {
		if _, err := q.Reap(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if count(t, admin, "state = 'dead' AND last_error = 'lease_expired'") != 1 || outboxCount(t, admin, "system.dlq_message_received") != 1 {
		t.Fatal("the reaper must write the dead state and exactly one DLQ event together")
	}
}

// A stale worker's second finish matches no row and therefore writes no second DLQ event.
func TestDeadEventIsWrittenOnce(t *testing.T) {
	admin, app, sys := startPG(t)
	q := queue.NewPostgresWith(openDB(t, app, sys), newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan queue.Delivery, 1)
	go q.Subscribe(ctx, "jobs-bulk", func(_ context.Context, d queue.Delivery) error { got <- d; return queue.Permanent(errors.New("x")) }, queue.SubOpts{})
	d := <-got
	eventually(t, "dead", func() bool { return count(t, admin, "state = 'dead'") == 1 })
	if err := d.Nack(0); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("stale nack: %v", err)
	}
	if err := d.Ack(); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("stale ack: %v", err)
	}
	if n := outboxCount(t, admin, "system.dlq_message_received"); n != 1 {
		t.Fatalf("%d DLQ events", n)
	}
}

// A system job (no workspace) loads its payload through the contract function, runs, and has no tenant event stream: the dead row and the
// metric are its record.
func TestSystemJobPayloadAndDeadWithoutTenantEvent(t *testing.T) {
	admin, app, sys := startPG(t)
	m := &rec{}
	q := queue.NewPostgresWith(openDB(t, app, sys), newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1, Metrics: m})
	if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.Nil, `{"sys":1}`)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seen := make(chan string, 1)
	go q.Subscribe(ctx, "jobs-bulk", func(_ context.Context, d queue.Delivery) error {
		seen <- string(d.Payload)
		return queue.Permanent(errors.New("x"))
	}, queue.SubOpts{})
	if p := <-seen; p != `{"sys": 1}` {
		t.Fatalf("system job payload %q", p)
	}
	eventually(t, "dead", func() bool { return count(t, admin, "state = 'dead' AND workspace_id IS NULL") == 1 })
	if outboxCount(t, admin, "system.dlq_message_received") != 0 || m.get("job_dead_total") != 1 {
		t.Fatal("a system job has no tenant event; the dead metric must count it")
	}
}

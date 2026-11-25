//go:build dbtest

package queue_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// Reviewer tests of the second pass (F00-U14-REVIEW-2), kept as regression tests; names unchanged. They hold a claim open on a real
// transaction, so they also kill the claim mutants the stress test alone could not.

var (
	earlyID = uuid.MustParse("00000000-0000-7000-8000-000000000001")
	lateID  = uuid.MustParse("00000000-0000-7000-8000-000000000002")
)

// hiddenEarly inserts the early row in an uncommitted producer transaction and the late row committed, then holds a real claim of the late
// row open. It returns the producer tx (to commit), and the holder's release and result channels.
type hiddenEarly struct {
	prod    pgx.Tx
	release chan struct{}
	once    sync.Once
	done    <-chan error
}

func (h *hiddenEarly) free() { h.once.Do(func() { close(h.release) }) }

func holdLateClaim(ctx context.Context, t *testing.T, admin *pgx.Conn, app, sys string, ws uuid.UUID, q *queue.PG) *hiddenEarly {
	t.Helper()
	c := connect(t, app)
	tx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err = tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, ws); err != nil { // tenant jobs are produced by the app role under the workspace context (the system role may insert only NULL-workspace jobs)
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, groupInsert, earlyID, ws); err != nil {
		t.Fatal(err)
	}
	if _, err = admin.Exec(ctx, groupInsert, lateID, ws); err != nil {
		t.Fatal(err)
	}
	h := &hiddenEarly{prod: tx, release: make(chan struct{})}
	claimed := make(chan uuid.UUID, 1)
	h.done = holdClaim(ctx, openDB(t, app, sys), q, claimed, h.release)
	t.Cleanup(h.free)
	if got := <-claimed; got != lateID {
		t.Fatalf("holder claimed %s", got)
	}
	return h
}

func waiters(admin *pgx.Conn) bool {
	var n int
	return admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND NOT granted`).Scan(&n) == nil && n > 0
}

func TestReview2RecheckAfterHolderCommits(t *testing.T) {
	admin, app, sys := startPG(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := queue.NewPostgresWith(openDB(t, app, sys), newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	ws := uuid.New()
	h := holdLateClaim(ctx, t, admin, app, sys, ws, q)
	if err := h.prod.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	ran, done := make(chan string, 1), make(chan struct{})
	go func() {
		defer close(done)
		_ = q.Subscribe(ctx, "jobs-bulk", func(_ context.Context, d queue.Delivery) error {
			select {
			case ran <- d.ID:
			default:
			}
			return nil
		}, queue.SubOpts{})
	}()
	defer func() { cancel(); <-done }()
	eventually(t, "waiter has selected the early row and waits on the lock", func() bool { return waiters(admin) })
	h.free()
	if err := <-h.done; err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-ran:
		t.Fatalf("worker ran %s while the original group member remained running", id)
	case <-time.After(500 * time.Millisecond):
	}
	if n := count(t, admin, "state = 'running' AND group_key = 'group'"); n != 1 {
		t.Fatalf("running=%d", n)
	}
}

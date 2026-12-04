//go:build dbtest

package queue_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// lostCommitDB commits every claim transaction and then reports a deadline error, the outcome of a cancellation that lands after the
// server committed: the caller cannot tell whether the claim happened.
type lostCommitDB struct {
	db.DB
	lost atomic.Int64
}
type claimSeenTx struct {
	db.Tx
	seen *atomic.Bool
}

func (t claimSeenTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	for _, q := range b.QueuedQueries {
		if strings.Contains(q.SQL, "SET state = 'running'") {
			t.seen.Store(true)
		}
	}
	return t.Tx.SendBatch(ctx, b)
}

func (l *lostCommitDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	var seen atomic.Bool
	err := l.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, claimSeenTx{tx, &seen}) })
	if err == nil && seen.Load() {
		l.lost.Add(1)
		return context.DeadlineExceeded
	}
	return err
}

// A claim whose commit outcome is lost (committed on the server, error on the client) must not strand the row running with its attempt
// charged: the claim is handed back, so the row is queued with no attempt once the subscriber has stopped.
func TestLostClaimCommitReleasesTheRow(t *testing.T) {
	admin, app, sys := startPG(t)
	l := &lostCommitDB{DB: openDB(t, app, sys)}
	q := queue.NewPostgresWith(l, newClock(), queue.PGOpts{IdleBackoff: 20 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	id := uuid.New()
	if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", id, `{}`)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { t.Error("delivered"); return nil }, queue.SubOpts{})
	}()
	eventually(t, "two claims lost and handed back", func() bool { return l.lost.Load() >= 2 })
	cancel()
	<-done
	if r := count(t, admin, "state = 'queued' AND attempts = 0 AND locked_by IS NULL"); r != 1 {
		t.Fatalf("after %d lost claims the row must be queued with no attempt charged", l.lost.Load())
	}
}

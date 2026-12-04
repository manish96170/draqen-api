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

// lostLoadDB commits the payload-load transaction (attempt charged, start stamped) and then reports a deadline error.
type lostLoadDB struct {
	db.DB
	lost atomic.Int64
}
type startSeenTx struct {
	db.Tx
	seen *atomic.Bool
}

func (t startSeenTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	for _, q := range b.QueuedQueries {
		if strings.Contains(q.SQL, "SET attempts = greatest") {
			t.seen.Store(true)
		}
	}
	return t.Tx.SendBatch(ctx, b)
}

func (l *lostLoadDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	var seen atomic.Bool
	err := l.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, startSeenTx{tx, &seen}) })
	if err == nil && seen.Load() {
		l.lost.Add(1)
		return context.DeadlineExceeded
	}
	return err
}

// The load commit is the one place the start is durable: when its outcome is lost the hand-back restores attempts and started_at to
// what they were before the claim (fresh job: 0 and NULL; retry: the earlier attempt's values).
func TestLostLoadCommitRestoresAttemptsAndStart(t *testing.T) {
	for _, prior := range []bool{false, true} {
		admin, app, sys := startPG(t)
		l := &lostLoadDB{DB: openDB(t, app, sys)}
		q := queue.NewPostgresWith(l, newClock(), queue.PGOpts{IdleBackoff: 20 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
		if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); err != nil {
			t.Fatal(err)
		}
		past, want := time.Now().UTC().Add(-time.Hour).Truncate(time.Second), 0
		if prior {
			want = 1
			if _, err := admin.Exec(context.Background(), `UPDATE jobs SET attempts = 1, started_at = $1`, past); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { t.Error("handler ran"); return nil }, queue.SubOpts{})
		}()
		eventually(t, "load commit lost", func() bool { return l.lost.Load() >= 2 })
		cancel()
		<-done
		var st *time.Time
		var n int
		if err := admin.QueryRow(context.Background(), `SELECT started_at, attempts FROM jobs WHERE state = 'queued'`).Scan(&st, &n); err != nil {
			t.Fatal(err)
		}
		if n != want || (prior && (st == nil || !st.Equal(past))) || (!prior && st != nil) {
			t.Fatalf("prior=%v: attempts=%d (want %d) started=%v", prior, n, want, st)
		}
	}
}

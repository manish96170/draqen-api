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

// failedReleaseDB loses the commit of the first claim and then fails every transaction (the cleanup connection is gone) until healed.
type failedReleaseDB struct {
	db.DB
	lost, down atomic.Bool
}

func (l *failedReleaseDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	if l.down.Load() {
		return errors.New("injected connection failure during release")
	}
	var seen atomic.Bool
	err := l.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, claimSeenTx{tx, &seen}) })
	if err == nil && seen.Load() {
		l.lost.Store(true)
		l.down.Store(true)
		return context.DeadlineExceeded
	}
	return err
}

// runUntilLost subscribes until the claim commit is lost, then stops the subscriber (the handler must never run).
func runUntilLost(t *testing.T, q *queue.PG, lost *atomic.Bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { t.Error("handler ran"); return nil }, queue.SubOpts{})
	}()
	eventually(t, "claim commit lost", lost.Load)
	cancel()
	<-done
}

// PR73-01: the claim committed, the hand-back also failed, the lease expires: no work ran, so the reaper refunds the attempt and never
// dead-letters the job, even at max_attempts = 1.
func TestUnstartedClaimStrandedByFailedReleaseIsRefundedNotKilled(t *testing.T) {
	admin, app, sys := startPG(t)
	l := &failedReleaseDB{DB: openDB(t, app, sys)}
	clk := newClock()
	q := queue.NewPostgresWith(l, clk, queue.PGOpts{IdleBackoff: 20 * time.Millisecond}, queue.PGConfig{Lease: time.Second, ReapEvery: -1})
	if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(context.Background(), `UPDATE jobs SET max_attempts = 1`); err != nil {
		t.Fatal(err)
	}
	runUntilLost(t, q, &l.lost)
	if count(t, admin, "state = 'running' AND attempts = 0") != 1 {
		t.Fatal("expected the stranded claim")
	}
	l.down.Store(false)
	clk.Advance(2 * time.Second)
	if n, err := queue.NewPostgresWith(l.DB, clk, queue.PGOpts{}, queue.PGConfig{Lease: time.Second, ReapEvery: -1}).Reap(context.Background()); err != nil || n != 1 {
		t.Fatalf("reap %d: %v", n, err)
	}
	if count(t, admin, "state = 'queued' AND attempts = 0 AND locked_by IS NULL AND started_at IS NULL AND heartbeat_at IS NULL AND finished_at IS NULL") != 1 {
		t.Fatalf("a claim that never ran must be refunded: dead=%d", count(t, admin, "state = 'dead'"))
	}
}

// PR73-02: a refunded lost claim leaves the lifecycle timestamps as they were: NULL for a fresh job, the earlier attempt's values for a retry.
func TestRefundedLostClaimKeepsLifecycleTimestamps(t *testing.T) {
	for _, prior := range []bool{false, true} {
		admin, app, sys := startPG(t)
		l := &lostCommitDB{DB: openDB(t, app, sys)}
		q := queue.NewPostgresWith(l, newClock(), queue.PGOpts{IdleBackoff: 20 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
		if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); err != nil {
			t.Fatal(err)
		}
		past := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
		if prior {
			if _, err := admin.Exec(context.Background(), `UPDATE jobs SET attempts = 1, started_at = $1, heartbeat_at = $2`, past, past.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return nil }, queue.SubOpts{})
		}()
		eventually(t, "claim lost", func() bool { return l.lost.Load() >= 1 })
		cancel()
		<-done
		var st, hb *time.Time
		if err := admin.QueryRow(context.Background(), `SELECT started_at, heartbeat_at FROM jobs`).Scan(&st, &hb); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
		if !prior && (st != nil || hb != nil) {
			t.Fatalf("fresh job gained timestamps: started=%v heartbeat=%v", st, hb)
		}
		if prior && (st == nil || !st.Equal(past) || hb == nil || !hb.Equal(past.Add(time.Minute))) {
			t.Fatalf("retry lost its earlier timestamps: started=%v heartbeat=%v", st, hb)
		}
	}
}

// The refund is only for work that never started: a claim whose handler began and then lost its lease keeps its attempt, and at
// max_attempts the reaper still dead-letters it.
func TestStartedClaimExpiredIsStillChargedAndKilled(t *testing.T) {
	admin, app, sys := startPG(t)
	clk := newClock()
	q := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{IdleBackoff: 20 * time.Millisecond}, queue.PGConfig{Lease: time.Second, ReapEvery: -1})
	if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(context.Background(), `UPDATE jobs SET max_attempts = 1`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	in, out, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		_ = q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { close(in); <-out; return nil }, queue.SubOpts{})
	}()
	<-in
	clk.Advance(2 * time.Second)
	if n, err := q.Reap(context.Background()); err != nil || n != 1 {
		t.Fatalf("reap %d: %v", n, err)
	}
	close(out)
	cancel()
	<-done
	if count(t, admin, "state = 'dead' AND attempts = 1 AND last_error = 'lease_expired'") != 1 {
		t.Fatal("a started claim that outlived its lease at max_attempts must be dead with its attempt charged")
	}
}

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

// flakyReleaseDB commits every claim and reports a deadline error (lost commit), then fails the next failN transactions (the release
// attempts) before they reach the database.
type flakyReleaseDB struct {
	db.DB
	failN   int64
	pending atomic.Int64
	lost    atomic.Int64
	failed  atomic.Int64
	onLoss  func() // runs when the claim commit is lost, before the error is returned (a cancelled caller)
}

func (l *flakyReleaseDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	if l.pending.Load() > 0 {
		l.pending.Add(-1)
		l.failed.Add(1)
		return errors.New("injected release failure")
	}
	var seen atomic.Bool
	err := l.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, claimSeenTx{tx, &seen}) })
	if err == nil && seen.Load() {
		l.lost.Add(1)
		l.pending.Store(l.failN)
		if l.onLoss != nil {
			l.onLoss()
		}
		return context.DeadlineExceeded
	}
	return err
}

// subscribeUntilLost runs a subscriber whose handler must never run, until n claims were lost, then stops it and waits for it.
func subscribeUntilLost(t *testing.T, q *queue.PG, lost *atomic.Int64, n int64) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { t.Error("handler ran"); return nil }, queue.SubOpts{})
	}()
	eventually(t, "claim commit lost", func() bool { return lost.Load() >= n })
	cancel()
	<-done
}

func publishPrior(t *testing.T, q *queue.PG, admin *pgx.Conn, prior bool, past time.Time) {
	t.Helper()
	if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); err != nil {
		t.Fatal(err)
	}
	if prior {
		if _, err := admin.Exec(context.Background(), `UPDATE jobs SET attempts = 1, started_at = $1, heartbeat_at = $1`, past); err != nil {
			t.Fatal(err)
		}
	}
}

// Lost claim commit, release succeeds at once or after failed attempts: the row is as before the claim (fresh: attempts 0, no start, no
// heartbeat; retry: attempts 1, the earlier started_at).
func TestLostClaimCommitReleaseRestoresRow(t *testing.T) {
	for _, c := range []struct {
		name  string
		prior bool
		failN int64
	}{{"fresh", false, 0}, {"retry", true, 0}, {"fresh-first-release-fails", false, 1}, {"retry-two-releases-fail", true, 2}} {
		t.Run(c.name, func(t *testing.T) {
			admin, app, sys := startPG(t)
			l := &flakyReleaseDB{DB: openDB(t, app, sys), failN: c.failN}
			q := queue.NewPostgresWith(l, newClock(), queue.PGOpts{IdleBackoff: 20 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
			past := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
			publishPrior(t, q, admin, c.prior, past)
			subscribeUntilLost(t, q, &l.lost, 1)
			var st, hb *time.Time
			var n int
			if err := admin.QueryRow(context.Background(), `SELECT started_at, heartbeat_at, attempts FROM jobs WHERE state = 'queued' AND locked_by IS NULL`).Scan(&st, &hb, &n); err != nil {
				t.Fatalf("row not queued and unlocked: %v", err)
			}
			if c.prior && (n != 1 || st == nil || !st.Equal(past)) || !c.prior && (n != 0 || st != nil || hb != nil) {
				t.Fatalf("attempts=%d started=%v heartbeat=%v", n, st, hb)
			}
			if c.failN > 0 && l.failed.Load() < c.failN {
				t.Fatalf("release was not retried: %d failures injected, %d seen", c.failN, l.failed.Load())
			}
		})
	}
}

// Double fault (lost commit, every release attempt fails): behaviour equals the unfixed code. The row stays running until the lease
// expires and the reaper requeues it with the attempt charged (a proposal awaiting owner: a claim acknowledgement needs a schema change).
func TestLostClaimCommitAllReleasesFailLeavesReaperPath(t *testing.T) {
	admin, app, sys := startPG(t)
	l := &flakyReleaseDB{DB: openDB(t, app, sys), failN: 99}
	clk := newClock()
	cfg := queue.PGConfig{Lease: time.Second, ReapEvery: -1}
	q := queue.NewPostgresWith(l, clk, queue.PGOpts{IdleBackoff: 20 * time.Millisecond}, cfg)
	publishPrior(t, q, admin, false, time.Time{})
	subscribeUntilLost(t, q, &l.lost, 1)
	if count(t, admin, "state = 'running' AND attempts = 1") != 1 {
		t.Fatal("expected the stranded claim")
	}
	clk.Advance(2 * time.Second)
	if n, err := queue.NewPostgresWith(l.DB, clk, queue.PGOpts{}, cfg).Reap(context.Background()); err != nil || n != 1 {
		t.Fatalf("reap %d: %v", n, err)
	}
	if count(t, admin, "state = 'queued' AND attempts = 1 AND last_error = 'lease_expired'") != 1 {
		t.Fatal("the reaper must recover the stranded claim as for a crash")
	}
}

// The release is fenced by the claim token: a late release of an old claim cannot touch the row once another claim holds it.
func TestStaleReleaseCannotTouchReclaimedRow(t *testing.T) {
	admin, app, sys := startPG(t)
	clk := newClock()
	cfg := queue.PGConfig{Lease: time.Second, ReapEvery: -1}
	q := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{}, cfg)
	publishPrior(t, q, admin, false, time.Time{})
	ctx := context.Background()
	_, staleRelease, ok, err := q.ClaimKeepingRelease(ctx, "jobs-bulk")
	if err != nil || !ok {
		t.Fatalf("first claim: %v %v", ok, err)
	}
	clk.Advance(2 * time.Second)
	if n, err := q.Reap(ctx); err != nil || n != 1 {
		t.Fatalf("reap %d: %v", n, err)
	}
	token2, _, ok, err := q.ClaimKeepingRelease(ctx, "jobs-bulk")
	if err != nil || !ok {
		t.Fatalf("second claim: %v %v", ok, err)
	}
	staleRelease()
	var by string
	var n int
	if err := admin.QueryRow(ctx, `SELECT locked_by, attempts FROM jobs WHERE state = 'running'`).Scan(&by, &n); err != nil || by != token2 || n != 2 {
		t.Fatalf("stale release touched the re-claimed row: locked_by=%q (want %q) attempts=%d (want 2): %v", by, token2, n, err)
	}
}

// The caller's context is cancelled at the moment the commit is lost (shutdown): the release runs on a fresh context and still hands the
// claim back.
func TestLostClaimCommitWithCancelledCallerStillReleases(t *testing.T) {
	admin, app, sys := startPG(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := &flakyReleaseDB{DB: openDB(t, app, sys), onLoss: cancel}
	q := queue.NewPostgresWith(l, newClock(), queue.PGOpts{IdleBackoff: 20 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	publishPrior(t, q, admin, false, time.Time{})
	if err := q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { t.Error("handler ran"); return nil }, queue.SubOpts{}); err != nil {
		t.Fatal(err)
	}
	if l.lost.Load() != 1 || count(t, admin, "state = 'queued' AND attempts = 0 AND locked_by IS NULL") != 1 {
		t.Fatalf("lost=%d: the claim must be handed back although the caller was cancelled", l.lost.Load())
	}
}

//go:build dbtest

package scheduler_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

var slot = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

func lead(t *testing.T, ctx context.Context, d db.DB, tk scheduler.Tick, sl time.Time) (bool, error) {
	t.Helper()
	return sched(t, d, tk).Lead(ctx, tk, sl)
}

func counting(n *atomic.Int64, hold time.Duration, err error) scheduler.Tick {
	return scheduler.Tick{Name: "tick-t", Cadence: time.Minute, Run: func(context.Context, time.Time) error {
		n.Add(1)
		time.Sleep(hold)
		return err
	}}
}

func ledger(t *testing.T, admin *pgx.Conn) int {
	t.Helper()
	var n int
	if err := admin.QueryRow(context.Background(), `SELECT count(*) FROM daily_job_runs WHERE job LIKE 'tick-t@%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Two instances (two pools) race for the same slot: exactly one runs it, once, and a later delivery of the slot does not run it again.
func TestTwoInstancesOneRuns(t *testing.T) {
	admin, sys := startPG(t)
	a, b := openDB(t, sys), openDB(t, sys)
	var n atomic.Int64
	tk := counting(&n, 300*time.Millisecond, nil)
	var wg sync.WaitGroup
	var ran atomic.Int64
	for _, d := range []db.DB{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := sched(t, d, tk).Lead(context.Background(), tk, slot)
			if err != nil && !errors.Is(err, scheduler.ErrLeaderBusy) {
				t.Error(err)
			}
			if ok {
				ran.Add(1)
			}
		}()
	}
	wg.Wait()
	if n.Load() != 1 || ran.Load() != 1 || ledger(t, admin) != 1 {
		t.Fatalf("runs=%d ran=%d ledger=%d, want 1 each", n.Load(), ran.Load(), ledger(t, admin))
	}
	for _, d := range []db.DB{a, b} {
		if ok, err := sched(t, d, tk).Lead(context.Background(), tk, slot); ok || err != nil {
			t.Fatalf("second delivery of the same slot: ran=%v err=%v", ok, err)
		}
	}
	if ok, err := lead(t, context.Background(), a, tk, slot.Add(time.Minute)); !ok || err != nil || n.Load() != 2 {
		t.Fatalf("next slot must run: ran=%v err=%v runs=%d", ok, err, n.Load())
	}
}

// A failed or panicking run rolls the ledger back: the slot can be retried, and the lock is gone with the transaction.
func TestFailedSlotCanBeRetried(t *testing.T) {
	admin, sys := startPG(t)
	d := openDB(t, sys)
	var n atomic.Int64
	if ok, err := lead(t, context.Background(), d, counting(&n, 0, errors.New("injected")), slot); ok || err == nil {
		t.Fatalf("ran=%v err=%v", ok, err)
	}
	pan := scheduler.Tick{Name: "tick-t", Cadence: time.Minute, Run: func(context.Context, time.Time) error { panic("boom") }}
	if ok, err := lead(t, context.Background(), d, pan, slot); ok || err == nil {
		t.Fatalf("panic: ran=%v err=%v", ok, err)
	}
	if ledger(t, admin) != 0 {
		t.Fatal("a failed slot left a ledger row")
	}
	if ok, err := lead(t, context.Background(), d, counting(&n, 0, nil), slot); !ok || err != nil {
		t.Fatalf("retry: ran=%v err=%v", ok, err)
	}
}

// A leader whose connection stalls (lock still held by an open transaction) keeps the others out; when it dies the lock goes with it and
// the slot is run once, by the next instance. The stale leader's transaction can never commit a second ledger row.
func TestStaleLeaderDoesNotRunTwice(t *testing.T) {
	admin, sys := startPG(t)
	d := openDB(t, sys)
	ctx := context.Background()
	stale, err := pgx.Connect(ctx, sys)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := stale.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('draqen.scheduler.tick-t', 0))`); err != nil {
		t.Fatal(err)
	}
	var n atomic.Int64
	if ok, err := lead(t, ctx, d, counting(&n, 0, nil), slot); ok || !errors.Is(err, scheduler.ErrLeaderBusy) || n.Load() != 0 {
		t.Fatalf("a live lock holder must keep others out: ran=%v err=%v runs=%d", ok, err, n.Load())
	}
	_ = stale.Close(ctx)
	if ok, err := lead(t, ctx, d, counting(&n, 0, nil), slot); !ok || err != nil || n.Load() != 1 || ledger(t, admin) != 1 {
		t.Fatalf("after the holder died: ran=%v err=%v runs=%d ledger=%d", ok, err, n.Load(), ledger(t, admin))
	}
}

// The system role reads no tenant data here: the ledger row is the nil-workspace row.
func TestLedgerRowIsNilWorkspace(t *testing.T) {
	admin, sys := startPG(t)
	var n atomic.Int64
	if _, err := lead(t, context.Background(), openDB(t, sys), counting(&n, 0, nil), slot); err != nil {
		t.Fatal(err)
	}
	var ws uuid.UUID
	if err := admin.QueryRow(context.Background(), `SELECT workspace_id FROM daily_job_runs WHERE job LIKE 'tick-t@%'`).Scan(&ws); err != nil || ws != uuid.Nil {
		t.Fatalf("ws=%v err=%v", ws, err)
	}
}

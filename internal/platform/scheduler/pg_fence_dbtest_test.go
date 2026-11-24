//go:build dbtest

package scheduler_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

const effectSQL = `INSERT INTO daily_job_runs (job, day, workspace_id) VALUES ($1, '2026-01-01', '00000000-0000-0000-0000-000000000000')`

func effects(t *testing.T, admin *pgx.Conn) int {
	t.Helper()
	var n int
	if err := admin.QueryRow(context.Background(), `SELECT count(*) FROM daily_job_runs WHERE job LIKE 'effect-%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// effectTick performs its database effect in the leader transaction, then runs after().
func effectTick(name string, after func() error) scheduler.Tick {
	return scheduler.Tick{Name: "tick-t", Cadence: time.Minute, Run: func(ctx context.Context, _ time.Time) error {
		tx, ok := scheduler.TxFrom(ctx)
		if !ok {
			return scheduler.ErrNoTx
		}
		if _, err := tx.Exec(ctx, effectSQL, name); err != nil {
			return err
		}
		return after()
	}}
}

// B01: the leader's connection dies while its callback is in flight and another instance takes the slot. Both callbacks start, but the
// stale one can no longer commit: its effect is rejected and the slot's effect exists exactly once.
func TestStaleLeaderIsFenced(t *testing.T) {
	admin, sys := startPG(t)
	a, b := openDB(t, sys), openDB(t, sys)
	started, release := make(chan struct{}), make(chan struct{})
	staleTick := effectTick("effect-stale", func() error { return nil })
	staleRun := staleTick.Run
	staleTick.Run = func(ctx context.Context, due time.Time) error {
		close(started)
		<-release
		return staleRun(ctx, due)
	}
	var wg sync.WaitGroup
	var staleRan bool
	wg.Add(1)
	go func() { defer wg.Done(); staleRan, _ = lead(t, context.Background(), a, staleTick, slot) }()
	<-started
	ct, err := admin.Exec(context.Background(), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename = 'draqen_system' AND state LIKE 'idle in transaction%'`)
	if err != nil || ct.RowsAffected() != 1 {
		t.Fatalf("terminate: %v %v", ct, err)
	}
	var ok bool
	for i := 0; i < 50 && !ok; i++ {
		time.Sleep(100 * time.Millisecond)
		ok, err = lead(t, context.Background(), b, effectTick("effect-new", func() error { return nil }), slot)
	}
	if !ok || err != nil {
		t.Fatalf("takeover: ran=%v err=%v", ok, err)
	}
	close(release)
	wg.Wait()
	if staleRan {
		t.Fatal("the stale leader must not report the slot as run")
	}
	if effects(t, admin) != 1 || ledger(t, admin) != 1 {
		t.Fatalf("effects=%d ledger=%d, want 1 each", effects(t, admin), ledger(t, admin))
	}
}

// B02: the effect and the marker are one transaction. An error or a panic after the effect leaves neither; the retry applies it once.
func TestEffectIsAtomicWithMarker(t *testing.T) {
	admin, sys := startPG(t)
	d := openDB(t, sys)
	for _, after := range []func() error{func() error { return errors.New("injected") }, func() error { panic("boom") }} {
		if ok, err := lead(t, context.Background(), d, effectTick("effect-a", after), slot); ok || err == nil {
			t.Fatalf("ran=%v err=%v", ok, err)
		}
		if effects(t, admin) != 0 || ledger(t, admin) != 0 {
			t.Fatalf("effects=%d ledger=%d after a failed run, want 0", effects(t, admin), ledger(t, admin))
		}
	}
	if ok, err := lead(t, context.Background(), d, effectTick("effect-a", func() error { return nil }), slot); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if effects(t, admin) != 1 || ledger(t, admin) != 1 {
		t.Fatalf("effects=%d ledger=%d", effects(t, admin), ledger(t, admin))
	}
}

// B04: with the default Lambda scheduler pool (2), two simultaneous leaders whose ticks open their own transaction both finish.
func TestDefaultPoolSimultaneousLeaders(t *testing.T) {
	_, sys := startPG(t)
	d := openPool(t, sys, 2)
	var inside atomic.Int64
	mk := func(n string) scheduler.Tick {
		return scheduler.Tick{Name: n, Cadence: time.Minute, Run: func(ctx context.Context, _ time.Time) error {
			inside.Add(1)
			time.Sleep(200 * time.Millisecond)
			return d.WithTx(ctx, db.TxOptions{System: true}, func(context.Context, db.Tx) error { return nil })
		}}
	}
	s := sched(t, d, mk("tick-x"), mk("tick-y"))
	var wg sync.WaitGroup
	var fails atomic.Int64
	for _, n := range []string{"tick-x", "tick-y"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, c := context.WithTimeout(context.Background(), 20*time.Second)
			defer c()
			if _, err := s.Lead(ctx, mk(n), slot); err != nil {
				t.Error(err)
				fails.Add(1)
			}
		}()
	}
	wg.Wait()
	if fails.Load() != 0 || inside.Load() != 2 {
		t.Fatalf("fails=%d ran=%d", fails.Load(), inside.Load())
	}
}

// M02: a tick that works through the leader transaction is cancelled at the budget (its in-flight SQL is aborted), the slot is not
// recorded and the lock is free for the retry.
func TestBudgetCancelsInFlightSQL(t *testing.T) {
	admin, sys := startPG(t)
	d := openDB(t, sys)
	slow := scheduler.Tick{Name: "tick-t", Cadence: time.Minute, Run: func(ctx context.Context, _ time.Time) error {
		tx, _ := scheduler.TxFrom(ctx)
		_, err := tx.Exec(ctx, `SELECT pg_sleep(60)`)
		return err
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if ok, err := lead(t, ctx, d, slow, slot); ok || err == nil || time.Since(start) > 10*time.Second {
		t.Fatalf("ran=%v err=%v after %v", ok, err, time.Since(start))
	}
	if ledger(t, admin) != 0 {
		t.Fatal("a timed out slot left a ledger row")
	}
	var n atomic.Int64
	if ok, err := lead(t, context.Background(), d, counting(&n, 0, nil), slot); !ok || err != nil {
		t.Fatalf("retry after the timeout: ran=%v err=%v", ok, err)
	}
}

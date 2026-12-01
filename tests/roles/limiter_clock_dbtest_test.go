//go:build dbtest

package roles

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// F4: the stored timestamp is taken after the row lock is won and never regresses, so a call that waited for the lock neither moves updated_at back nor
// leaks the elapsed time twice.
func TestLimiterTimestampIsTakenAfterTheRowLock(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	sys, su := e.conn(t, "draqen_system", "draqen"), e.conn(t, "postgres", "draqen")
	var lvl float64
	var at time.Time
	if err := sys.QueryRow(ctx, mergeSQL, wsA, "user", "slow", "r", 10.0, 100.0, 1.0).Scan(&lvl, &at); err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(ctx, `UPDATE rate_limit_buckets SET updated_at = now() - interval '5 seconds' WHERE subject_id = 'slow'`); err != nil {
		t.Fatal(err)
	}
	var level0 float64
	var t0 time.Time
	if err := su.QueryRow(ctx, `SELECT level, updated_at FROM rate_limit_buckets WHERE subject_id = 'slow'`).Scan(&level0, &t0); err != nil {
		t.Fatal(err)
	}
	hc, err := pgx.Connect(ctx, e.dsn("postgres", "draqen"))
	if err != nil {
		t.Fatal(err)
	}
	defer hc.Close(ctx)
	hold, err := hc.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(ctx, `SELECT 1 FROM rate_limit_buckets WHERE subject_id = 'slow' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var callErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		callErr = sys.QueryRow(ctx, mergeSQL, wsA, "user", "slow", "r", 0.0, 100.0, 1.0).Scan(&lvl, &at)
	}()
	time.Sleep(700 * time.Millisecond)
	var release time.Time
	if err := hold.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&release); err != nil {
		t.Fatal(err)
	}
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if callErr != nil {
		t.Fatal(callErr)
	}
	var level1 float64
	var t1 time.Time
	if err := su.QueryRow(ctx, `SELECT level, updated_at FROM rate_limit_buckets WHERE subject_id = 'slow'`).Scan(&level1, &t1); err != nil {
		t.Fatal(err)
	}
	if t1.Before(release) || !t1.After(t0) {
		t.Fatalf("updated_at %v is before the lock was won (released %v, previous %v)", t1, release, t0)
	}
	if want := math.Max(0, level0-t1.Sub(t0).Seconds()); math.Abs(level1-want) > 0.01 {
		t.Fatalf("the leak is not computed up to the stored time: level %v, want %v", level1, want)
	}
}

func TestLimiterTimestampNeverRegresses(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	sys, su := e.conn(t, "draqen_system", "draqen"), e.conn(t, "postgres", "draqen")
	var lvl float64
	var at time.Time
	if err := sys.QueryRow(ctx, mergeSQL, wsA, "user", "future", "r", 10.0, 100.0, 1.0).Scan(&lvl, &at); err != nil {
		t.Fatal(err)
	}
	var future time.Time
	if err := su.QueryRow(ctx, `UPDATE rate_limit_buckets SET updated_at = now() + interval '1 hour' WHERE subject_id = 'future' RETURNING updated_at`).Scan(&future); err != nil {
		t.Fatal(err)
	}
	if err := sys.QueryRow(ctx, mergeSQL, wsA, "user", "future", "r", 1.0, 100.0, 1.0).Scan(&lvl, &at); err != nil || math.Abs(lvl-11) > 0.01 {
		t.Fatalf("no leak may be counted for a negative interval: %v %v", lvl, err)
	}
	var after time.Time
	if err := su.QueryRow(ctx, `SELECT updated_at FROM rate_limit_buckets WHERE subject_id = 'future'`).Scan(&after); err != nil || after.Before(future) {
		t.Fatalf("updated_at regressed from %v to %v (%v)", future, after, err)
	}
}

// R2-1: the key is inserted by another transaction that has not committed. The caller waits for it, and its stored time and leak are taken after
// that commit, not before the wait.
func TestLimiterFirstInsertRaceStoresATimeAfterTheCommit(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	sys, su := e.conn(t, "draqen_system", "draqen"), e.conn(t, "postgres", "draqen")
	ac, err := pgx.Connect(ctx, e.dsn("postgres", "draqen"))
	if err != nil {
		t.Fatal(err)
	}
	defer ac.Close(ctx)
	a, err := ac.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var t0 time.Time
	if err := a.QueryRow(ctx, `INSERT INTO rate_limit_buckets (subject_kind, subject_id, dimension, workspace_id, level, capacity, leak_per_s, updated_at)
	  VALUES ('user', 'race', 'r', $1, 10, 100, 1, clock_timestamp()) RETURNING updated_at`, wsA).Scan(&t0); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		var l float64
		var at time.Time
		done <- sys.QueryRow(ctx, mergeSQL, wsA, "user", "race", "r", 5.0, 100.0, 1.0).Scan(&l, &at)
	}()
	time.Sleep(700 * time.Millisecond)
	var commit time.Time
	if err := a.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&commit); err != nil {
		t.Fatal(err)
	}
	if err := a.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var level float64
	var t1 time.Time
	if err := su.QueryRow(ctx, `SELECT level, updated_at FROM rate_limit_buckets WHERE subject_id = 'race'`).Scan(&level, &t1); err != nil {
		t.Fatal(err)
	}
	if t1.Before(commit) {
		t.Fatalf("updated_at %v was read before the other insert committed (%v)", t1, commit)
	}
	if want := math.Max(0, 10-t1.Sub(t0).Seconds()) + 5; math.Abs(level-want) > 0.01 {
		t.Fatalf("level %v, want %v (leak up to the stored time, cost added once)", level, want)
	}
}

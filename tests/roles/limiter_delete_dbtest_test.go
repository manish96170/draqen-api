//go:build dbtest

package roles

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// R3-1: ON CONFLICT DO NOTHING locks nothing. The existing row is deleted (and maybe replaced) between that insert and the row lock: the call must try again
// until it has locked a row, read the clock only then, and decide the cross-workspace refusal from the locked row, not from "no row found".
func mergeAcrossADelete(t *testing.T, e *env, id string, replace bool) (level float64, at, commit time.Time, err error) {
	t.Helper()
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	if err := sys.QueryRow(ctx, mergeSQL, wsA, "user", id, "r", 10.0, 100.0, 1.0).Scan(&level, &at); err != nil {
		t.Fatal(err)
	}
	ac, cerr := pgx.Connect(ctx, e.dsn("postgres", "draqen"))
	if cerr != nil {
		t.Fatal(cerr)
	}
	defer ac.Close(ctx)
	a, cerr := ac.Begin(ctx)
	if cerr != nil {
		t.Fatal(cerr)
	}
	if _, cerr = a.Exec(ctx, `SELECT 1 FROM rate_limit_buckets WHERE subject_id = $1 FOR UPDATE`, id); cerr != nil {
		t.Fatal(cerr)
	}
	done := make(chan error, 1)
	go func() { done <- sys.QueryRow(ctx, mergeSQL, wsA, "user", id, "r", 5.0, 100.0, 1.0).Scan(&level, &at) }()
	time.Sleep(600 * time.Millisecond)
	if _, cerr = a.Exec(ctx, `DELETE FROM rate_limit_buckets WHERE subject_id = $1`, id); cerr != nil {
		t.Fatal(cerr)
	}
	if replace {
		if _, cerr = a.Exec(ctx, `INSERT INTO rate_limit_buckets (subject_kind, subject_id, dimension, workspace_id, level, capacity, leak_per_s, updated_at)
		  VALUES ('user', $1, 'r', $2, 20, 100, 1, clock_timestamp())`, id, wsA); cerr != nil {
			t.Fatal(cerr)
		}
	}
	if cerr = a.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&commit); cerr != nil {
		t.Fatal(cerr)
	}
	if cerr = a.Commit(ctx); cerr != nil {
		t.Fatal(cerr)
	}
	return level, at, commit, <-done
}

func TestLimiterRetriesWhenTheRowIsDeletedBeforeTheLock(t *testing.T) {
	e := setup(t)
	level, at, commit, err := mergeAcrossADelete(t, e, "gone", false)
	if err != nil {
		t.Fatalf("a deleted row must not read as another workspace's key: %v", err)
	}
	if math.Abs(level-5) > 0.001 || at.Before(commit) {
		t.Fatalf("level %v at %v, want a fresh bucket holding the cost (commit %v)", level, at, commit)
	}
	var ws string
	if err := e.conn(t, "postgres", "draqen").QueryRow(context.Background(), `SELECT workspace_id::text FROM rate_limit_buckets WHERE subject_id = 'gone'`).Scan(&ws); err != nil || ws != wsA.String() {
		t.Fatalf("the bucket is not the caller's: %q %v", ws, err)
	}
}

func TestLimiterTakesTheClockAfterAReplacementRowIsLocked(t *testing.T) {
	e := setup(t)
	level, at, commit, err := mergeAcrossADelete(t, e, "swapped", true)
	if err != nil {
		t.Fatal(err)
	}
	if at.Before(commit) {
		t.Fatalf("stored time %v is older than the replacement's commit %v", at, commit)
	}
	if math.Abs(level-(20-at.Sub(commit).Seconds()+5)) > 1.01 || level < 24 {
		t.Fatalf("level %v: the replacement's 20 is lost or the cost is not added once", level)
	}
}

func TestLimiterNeverRaisesTheCrossWorkspaceErrorForAnAbsentRow(t *testing.T) {
	e := setup(t)
	if _, err := e.conn(t, "draqen_system", "draqen").Exec(context.Background(), mergeSQL, wsB, "user", "fresh", "r", 1.0, 10.0, 1.0); err != nil {
		t.Fatal(err)
	}
}

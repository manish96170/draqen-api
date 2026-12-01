//go:build dbtest

package roles

import (
	"context"
	"testing"
	"time"
)

// A hostile search_path (a temp table and a temp function shadowing what the body uses) changes nothing: the body is schema-qualified and pinned.
func TestLimiterFunctionsIgnoreAHostileSearchPath(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	for _, q := range []string{`CREATE TEMP TABLE rate_limit_buckets (subject_kind text, subject_id text, dimension text, workspace_id uuid, level float8, capacity float8, leak_per_s float8, updated_at timestamptz)`, `SET search_path = pg_temp, public`} {
		if _, err := sys.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	var lvl float64
	var at time.Time
	if err := sys.QueryRow(ctx, mergeSQL, wsA, "user", "u", "r", 2.0, 10.0, 0.0).Scan(&lvl, &at); err != nil || lvl != 2 {
		t.Fatalf("%v %v", lvl, err)
	}
	var n int
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM pg_temp.rate_limit_buckets`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the shadow table was written: %d %v", n, err)
	}
	if err := e.conn(t, "postgres", "draqen").QueryRow(ctx, `SELECT count(*) FROM public.rate_limit_buckets`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the real table has %d rows: %v", n, err)
	}
}

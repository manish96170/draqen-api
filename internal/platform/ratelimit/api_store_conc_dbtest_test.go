//go:build dbtest

package ratelimit_test

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// Concurrent request transactions that share two buckets, listed in opposite orders, add up exactly and never deadlock (the function locks in one fixed order).
func TestConcurrentMergesAreExact(t *testing.T) {
	e := startPG(t)
	const workers, rounds = 16, 6
	d := e.openAPI(t)
	var wg sync.WaitGroup
	errs := make(chan error, workers*rounds)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := 0; r < rounds; r++ {
				ks := []string{"x", "y"}
				if (w+r)%2 == 1 {
					ks = []string{"y", "x"}
				}
				b := ids.New().String()
				errs <- d.WithTx(bg, db.TxOptions{Workspace: wsA, Retry: -1}, func(ctx context.Context, tx db.Tx) error {
					var ds []ratelimit.Delta
					for _, k := range ks {
						ds = append(ds, ratelimit.Delta{Key: key(wsA, k), Cost: 1, Capacity: 3.6, Batch: b})
					}
					if _, err := ratelimit.NewAPIStore().MergeTx(ctx, ds); err != nil {
						return err
					}
					return ratelimit.NewAPIStore().AddUsageTx(ctx, []ratelimit.UsageRow{{Workspace: wsA, Hour: time.Now(), CredKind: "api_key", CredID: uuid.Nil, Endpoint: "GET /x", Requests: 1, Cost: 2, Batch: b}})
				})
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("a concurrent merge failed (deadlock or lost lock?): %v", err)
		}
	}
	for _, k := range []string{"x", "y"} {
		m, err := mergeKey(t, d, k)
		if err != nil || math.Abs(m-workers*rounds) > 0.5 {
			t.Fatalf("bucket %s holds %v, want %d: %v", k, m, workers*rounds, err)
		}
	}
	if got := e.scalar(t, `SELECT requests FROM api_usage_hourly`); got != workers*rounds {
		t.Fatalf("usage rows added %d, want %d", got, workers*rounds)
	}
}

func mergeKey(t testing.TB, d db.DB, id string) (lvl float64, err error) {
	t.Helper()
	err = d.WithTx(bg, db.TxOptions{Workspace: wsA}, func(ctx context.Context, tx db.Tx) error {
		m, err := ratelimit.NewAPIStore().MergeTx(ctx, []ratelimit.Delta{{Key: key(wsA, id), Capacity: 3.6}})
		if err == nil {
			lvl = m[0].Level
		}
		return err
	})
	return lvl, err
}

// APIStore and PgStore share one row per bucket: what a request transaction merged is what the worker store reads.
func TestAPIStoreAndPgStoreShareBuckets(t *testing.T) {
	e := startPG(t)
	if _, err := mergeAs(t, e.openAPI(t), wsA, ids.New().String(), 7); err != nil {
		t.Fatal(err)
	}
	pg, _ := e.store(t)
	m, err := pg.Merge(bg, []ratelimit.Delta{{Key: key(wsA, "u"), Capacity: 3.6}})
	if err != nil || math.Abs(m[0].Level-7) > 0.1 {
		t.Fatalf("PgStore reads %v (%v), want 7", m, err)
	}
}

// The runtime roles: the app role reaches buckets only through ops.limiter_merge; nothing else may call it; the pinned shape of both functions.
func TestLimiterFunctionGrants(t *testing.T) {
	e := startPG(t)
	app, sys := connect(t, e.app), connect(t, e.sys)
	for _, q := range []string{`SELECT 1 FROM rate_limit_buckets`, `SELECT ops.limiter_merge_bucket(NULL, 'user', 'x', 'd', 1, 1, 1)`, `SELECT ops.limiter_read_bucket(NULL, 'user', 'x', 'd')`} {
		if _, err := app.Exec(bg, q); sqlState(err) != "42501" {
			t.Fatalf("draqen_app must not run %q: %v", q, err)
		}
	}
	for _, q := range []string{`SELECT ops.limiter_merge(NULL, '[]'::jsonb)`, `SELECT ops.limiter_add_usage(NULL, '[]'::jsonb)`} {
		if _, err := sys.Exec(bg, q); sqlState(err) != "42501" {
			t.Fatalf("draqen_system must not run %q: %v", q, err)
		}
	}
	var def, inv bool
	var owner, path string
	if err := e.admin.QueryRow(bg, `SELECT prosecdef, proowner::regrole::text, proconfig[1] FROM pg_proc WHERE oid = 'ops.limiter_merge(uuid, jsonb)'::regprocedure`).Scan(&def, &owner, &path); err != nil {
		t.Fatal(err)
	}
	if !def || owner != "draqen_definer" || path != "search_path=pg_catalog, pg_temp" {
		t.Fatalf("ops.limiter_merge: definer %v owner %s %s", def, owner, path)
	}
	if err := e.admin.QueryRow(bg, `SELECT prosecdef FROM pg_proc WHERE oid = 'ops.limiter_add_usage(uuid, jsonb)'::regprocedure`).Scan(&inv); err != nil || inv {
		t.Fatalf("ops.limiter_add_usage must run with the rights of the caller: %v %v", inv, err)
	}
	if e.scalar(t, `SELECT count(*) FROM pg_proc p, aclexplode(p.proacl) a WHERE p.proname IN ('limiter_merge', 'limiter_add_usage') AND a.grantee = 0`) != 0 {
		t.Fatal("PUBLIC can execute a limiter function")
	}
}

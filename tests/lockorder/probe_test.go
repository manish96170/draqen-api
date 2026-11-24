//go:build dbtest

package lockorder

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func isNotAvailable(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "55P03"
}

func beginIn(ctx context.Context, pool *pgxpool.Pool, ws string) (pgx.Tx, int32, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	var pid int32
	if err = tx.QueryRow(ctx, beginSQL, ws).Scan(&pid, new(bool), new(bool)); err != nil {
		_ = tx.Rollback(context.WithoutCancel(ctx))
		return nil, 0, err
	}
	return tx, pid, nil
}

// probe reports whether another transaction currently holds the row: NOWAIT fails with 55P03 exactly when it is locked.
func probe(ctx context.Context, pool *pgxpool.Pool, ws string, r res) (bool, error) {
	tx, _, err := beginIn(ctx, pool, ws)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err = tx.Exec(ctx, r.sql(" NOWAIT")); err != nil {
		if isNotAvailable(err) {
			return true, nil
		}
		return false, err
	}
	return false, nil
}

// blockedBy polls until the backend pid is blocked behind blocker (bounded by ctx; the poll is on the lock state, no fixed sleeps).
func blockedBy(ctx context.Context, pool *pgxpool.Pool, pid, blocker int32) error {
	tick := time.NewTicker(2 * time.Millisecond)
	defer tick.Stop()
	for {
		var b bool
		if err := pool.QueryRow(ctx, "SELECT $2::int = ANY(pg_blocking_pids($1::int))", pid, blocker).Scan(&b); err != nil {
			return err
		}
		if b {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// checkLockTimeout waits on a held row under the harness's own session setup and requires 55P03 after about two seconds (not 20, not 0).
func checkLockTimeout(t *testing.T, d *testkit.TestDB) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ws := pairWorkspace(200, 0)
	seed(ctx, t, d.Pool(), ws)
	holder, _, err := beginIn(ctx, d.Pool(), ws)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.WithoutCancel(ctx)) }()
	if _, err = holder.Exec(ctx, rStatus.sql("")); err != nil {
		t.Fatal(err)
	}
	waiter, _, err := beginIn(ctx, d.Pool(), ws)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = waiter.Rollback(context.WithoutCancel(ctx)) }()
	start := time.Now()
	wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
	defer wcancel()
	_, err = waiter.Exec(wctx, rStatus.sql(""))
	if elapsed := time.Since(start); !isNotAvailable(err) || elapsed < 1500*time.Millisecond || elapsed > 6*time.Second {
		t.Fatalf("a blocked lock must fail with 55P03 after about 2s, got %v after %v", err, elapsed)
	}
}

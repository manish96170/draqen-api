//go:build dbtest

package ratelimit_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// Concurrent request transactions add to one hourly row: no lost update, and a replayed batch counts once even when it races itself.
func TestAPIStoreUsageConcurrent(t *testing.T) {
	e := startPG(t)
	d, s := e.apiDB(t), ratelimit.NewAPIStore()
	h := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := 0; i < 32; i++ {
		for _, batch := range []string{fmt.Sprintf("own-%d", i), "shared"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- e.inTx(t, d, db.TxOptions{Workspace: wsA}, func(ctx context.Context) error {
					return s.AddUsage(ctx, []ratelimit.UsageRow{urow(wsA, h, 1, 2, batch)})
				})
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := usageRows(t, e); len(got) != 1 || got[0].Requests != 33 || got[0].Cost != 66 {
		t.Fatalf("32 own batches plus one shared batch counted once: %+v", got)
	}
}

// The write belongs to the request transaction: rolled back with it, refused outside one, refused for another workspace, and the bucket tables
// are never touched.
func TestAPIStoreWritesOnlyInTheRequestTransaction(t *testing.T) {
	e := startPG(t)
	d, s := e.apiDB(t), ratelimit.NewAPIStore()
	h := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	err := e.inTx(t, d, db.TxOptions{Workspace: wsA}, func(ctx context.Context) error {
		if err := s.AddUsage(ctx, []ratelimit.UsageRow{urow(wsA, h, 1, 1, "rb")}); err != nil {
			return err
		}
		return errBoom
	})
	if !errors.Is(err, errBoom) || len(usageRows(t, e)) != 0 {
		t.Fatalf("the usage rolls back with the request: %v %+v", err, usageRows(t, e))
	}
	if err := s.AddUsage(bg, []ratelimit.UsageRow{urow(wsA, h, 1, 1, "x")}); !errors.Is(err, ratelimit.ErrOutsideTx) {
		t.Fatalf("outside a transaction: %v", err)
	}
	err = e.inTx(t, d, db.TxOptions{Workspace: wsA}, func(ctx context.Context) error {
		return s.AddUsage(ctx, []ratelimit.UsageRow{urow(wsA, h, 1, 1, "ok"), urow(wsB, h, 1, 1, "ok")})
	})
	if !errors.Is(err, ratelimit.ErrInvalid) || len(usageRows(t, e)) != 0 {
		t.Fatalf("a row of another workspace is refused, nothing written: %v", err)
	}
	err = e.inTx(t, d, db.TxOptions{Workspace: wsA, ReadOnly: true}, func(ctx context.Context) error {
		return s.AddUsage(ctx, []ratelimit.UsageRow{urow(wsA, h, 1, 1, "ro")})
	})
	if !errors.Is(err, ratelimit.ErrOutsideTx) {
		t.Fatalf("read-only transaction: %v", err)
	}
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: key(wsA, "u"), Cost: 1, Capacity: 10, Batch: "m1"}}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`SELECT count(*) FROM rate_limit_buckets`, `SELECT count(*) FROM consumer_inbox`} {
		if n := e.scalar(t, q); n != 0 {
			t.Fatalf("%s = %d: Merge wrote to the database", q, n)
		}
	}
}

// Error paths: a cancelled context fails the write and leaves nothing; a database error surfaces and the transaction is not committed.
func TestAPIStoreErrorPaths(t *testing.T) {
	e := startPG(t)
	d, s := e.apiDB(t), ratelimit.NewAPIStore()
	h := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithCancel(bg)
	err := d.WithTx(ctx, db.TxOptions{Workspace: wsA}, func(ctx context.Context, _ db.Tx) error {
		cancel()
		return s.AddUsage(ctx, []ratelimit.UsageRow{urow(wsA, h, 1, 1, "c")})
	})
	if !errors.Is(err, context.Canceled) || len(usageRows(t, e)) != 0 {
		t.Fatalf("cancel: %v %+v", err, usageRows(t, e))
	}
	e.exec(t, `ALTER TABLE api_usage_hourly RENAME TO api_usage_hourly_x`)
	err = e.inTx(t, d, db.TxOptions{Workspace: wsA}, func(ctx context.Context) error {
		return s.AddUsage(ctx, []ratelimit.UsageRow{urow(wsA, h, 1, 1, "")})
	})
	if err == nil {
		t.Fatal("a missing table must fail the write")
	}
	e.exec(t, `ALTER TABLE api_usage_hourly_x RENAME TO api_usage_hourly`)
	if n := e.scalar(t, `SELECT count(*) FROM idempotency_keys WHERE scope = 'ratelimit.usage'`); n != 0 || len(usageRows(t, e)) != 0 {
		t.Fatalf("nothing committed: %d", n)
	}
}

//go:build dbtest

package ratelimit_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// v7At is a UUIDv7 dated at, the id shape the engine uses (ids.New): the database ages a batch by this timestamp.
func v7At(at time.Time) string {
	u := uuid.UUID(ids.New())
	ms := uint64(at.UnixMilli())
	for i := 0; i < 6; i++ {
		u[i] = byte(ms >> (8 * (5 - i)))
	}
	return u.String()
}

func mergeAs(t testing.TB, d db.DB, ws uuid.UUID, batch string, cost float64) ([]ratelimit.Merged, error) {
	t.Helper()
	var out []ratelimit.Merged
	err := d.WithTx(bg, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) (err error) {
		out, err = ratelimit.NewAPIStore().MergeTx(ctx, []ratelimit.Delta{{Key: key(ws, "u"), Cost: cost, Capacity: 3.6, Batch: batch}})
		return err
	})
	return out, err
}

func usageAs(d db.DB, ws uuid.UUID, batch string, n int64) error {
	row := ratelimit.UsageRow{Workspace: ws, Hour: time.Now(), CredKind: "api_key", CredID: uuid.MustParse("00000000-0000-4000-8000-0000000000c1"), Endpoint: "GET /x", Requests: n, Cost: n, Batch: batch}
	return d.WithTx(bg, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		return ratelimit.NewAPIStore().AddUsageTx(ctx, []ratelimit.UsageRow{row})
	})
}

// A batch counts once whichever connection or process replays it: the second call comes from a FRESH pool (new connections), not from the same object.
func TestReplayCountsOnceAcrossFreshPools(t *testing.T) {
	e := startPG(t)
	b := ids.New().String()
	first, err := mergeAs(t, e.openAPI(t), wsA, b, 3)
	if err != nil || first[0].Level < 2.99 {
		t.Fatalf("first apply: %v %v", first, err)
	}
	again, err := mergeAs(t, e.openAPI(t), wsA, b, 3)
	if err != nil || again[0].Level > 3.01 {
		t.Fatalf("a replay from a fresh pool counted again: %v %v", again, err)
	}
	if _, err := mergeAs(t, e.openAPI(t), wsA, b, 4); !errors.Is(err, ratelimit.ErrBatchMismatch) {
		t.Fatalf("a batch id reused with other content: %v", err)
	}
	if got := e.scalar(t, `SELECT count(*) FROM idempotency_keys WHERE scope = 'ratelimit.merge'`); got != 1 {
		t.Fatalf("receipts: %d", got)
	}
	u := ids.New().String()
	for i := 0; i < 3; i++ {
		if err := usageAs(e.openAPI(t), wsA, u, 5); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.scalar(t, `SELECT requests FROM api_usage_hourly`); got != 5 {
		t.Fatalf("usage replayed three times counts %d, want 5", got)
	}
	if err := usageAs(e.openAPI(t), wsA, u, 6); !errors.Is(err, ratelimit.ErrBatchMismatch) {
		t.Fatalf("usage batch reused with other rows: %v", err)
	}
}

// Receipt retention is 35 days; a batch id outside the 34 day window is refused, so a purged receipt can never let a replay count twice.
func TestReceiptExpiryAndStaleBatches(t *testing.T) {
	e := startPG(t)
	d := e.openAPI(t)
	for name, at := range map[string]time.Time{"35 days old": time.Now().Add(-35 * 24 * time.Hour), "2 days ahead": time.Now().Add(48 * time.Hour)} {
		if _, err := mergeAs(t, d, wsA, v7At(at), 1); !errors.Is(err, ratelimit.ErrStaleBatch) {
			t.Fatalf("%s: %v", name, err)
		}
		if err := usageAs(d, wsA, v7At(at), 1); !errors.Is(err, ratelimit.ErrStaleBatch) {
			t.Fatalf("usage %s: %v", name, err)
		}
	}
	if e.scalar(t, `SELECT (SELECT count(*) FROM rate_limit_buckets) + (SELECT count(*) FROM idempotency_keys) + (SELECT count(*) FROM api_usage_hourly)`) != 0 {
		t.Fatal("a refused stale batch wrote something")
	}
	old := v7At(time.Now().Add(-33 * 24 * time.Hour))
	if _, err := mergeAs(t, d, wsA, old, 2); err != nil {
		t.Fatal(err)
	}
	if got := e.scalar(t, `SELECT round(extract(epoch FROM expires_at - now()) / 86400) FROM idempotency_keys WHERE scope = 'ratelimit.merge'`); got != 35 {
		t.Fatalf("a receipt lives %d days, want 35", got)
	}
	if _, err := mergeAs(t, e.openAPI(t), wsA, old, 2); err != nil || e.scalar(t, `SELECT count(*) FROM idempotency_keys`) != 1 {
		t.Fatalf("a replay inside the window must answer from the receipt: %v", err)
	}
	e.exec(t, `DELETE FROM idempotency_keys`)
	if _, err := mergeAs(t, d, wsA, v7At(time.Now().Add(-34*24*time.Hour-time.Hour)), 2); !errors.Is(err, ratelimit.ErrStaleBatch) {
		t.Fatalf("after the receipt is gone, an id past the window must be refused: %v", err)
	}
}

// The database itself refuses another workspace, a missing context and a read-only transaction; nothing of a refused call is stored.
func TestCrossWorkspaceAndNoTxRefusal(t *testing.T) {
	e := startPG(t)
	d := e.openAPI(t)
	foreign := `[{"w":"` + wsB.String() + `","k":"user","i":"u","d":"requests","c":1,"p":10}]`
	err := d.WithTx(bg, db.TxOptions{Workspace: wsA}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `SELECT * FROM ops.limiter_merge(NULL, $1::jsonb)`, foreign)
		return err
	})
	if sqlState(err) != "42501" {
		t.Fatalf("an item of another workspace: %v", err)
	}
	if _, err := ratelimit.NewAPIStore().MergeTx(bg, []ratelimit.Delta{{Key: key(wsA, "u"), Cost: 1, Capacity: 10}}); !errors.Is(err, ratelimit.ErrOutsideTx) {
		t.Fatalf("no transaction: %v", err)
	}
	err = d.WithTx(bg, db.TxOptions{Workspace: wsA, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		_, err := ratelimit.NewAPIStore().MergeTx(ctx, []ratelimit.Delta{{Key: key(wsA, "u"), Cost: 1, Capacity: 10}})
		return err
	})
	if !errors.Is(err, ratelimit.ErrOutsideTx) {
		t.Fatalf("read-only transaction: %v", err)
	}
	c, err := pgx.Connect(bg, e.app)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(bg)
	for _, ctxSetting := range []string{"", "00000000-0000-0000-0000-000000000000"} {
		_ = c.QueryRow(bg, `SELECT set_config('app.workspace_id', $1, false)`, ctxSetting).Scan(new(string))
		_, err = c.Exec(bg, `SELECT * FROM ops.limiter_merge(NULL, '[]'::jsonb)`)
		if sqlState(err) != "42501" {
			t.Fatalf("no workspace context %q: %v", ctxSetting, err)
		}
		_, err = c.Exec(bg, `SELECT ops.limiter_add_usage(NULL, '[]'::jsonb)`)
		if sqlState(err) != "42501" {
			t.Fatalf("usage without workspace context %q: %v", ctxSetting, err)
		}
	}
	if e.scalar(t, `SELECT count(*) FROM rate_limit_buckets`) != 0 {
		t.Fatal("a refused call wrote a bucket")
	}
}

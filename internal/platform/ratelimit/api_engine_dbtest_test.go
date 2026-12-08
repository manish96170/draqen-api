//go:build dbtest

package ratelimit_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

var (
	route = &router.Route{Method: "GET", Pattern: "/v1/things", OperationID: "listThings"}
	user  = uuid.MustParse("00000000-0000-4000-8000-000000000011")
)

// apiEngine is one instance of the api profile: its own pool, its own store, its own engine.
func apiEngine(t testing.TB, e env, clk clock.Clock) (*ratelimit.Engine, *faultPool) {
	t.Helper()
	fp := e.openAPI(t)
	en, err := ratelimit.New(ratelimit.Config{Clock: clk, TxStore: ratelimit.NewAPIStore(), Metrics: noMetrics{}, Aggregate: ratelimit.Limits{Requests: -1},
		Defaults: map[ratelimit.SubjectKind]ratelimit.Limits{"user": {10, 0}}})
	if err != nil {
		t.Fatal(err)
	}
	return en, fp
}

func sub(ws uuid.UUID) ratelimit.Subject {
	return ratelimit.Subject{Kind: "user", ID: user.String(), Workspace: ws}
}

func admit(t testing.TB, en *ratelimit.Engine, ws uuid.UUID, n int) (ok int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := en.Admit(bg, sub(ws), route, 1); err == nil {
			ok++
		}
		en.Record(ratelimit.UsageEvent{Workspace: ws, CredKind: "api_key", CredID: user, Endpoint: "GET /v1/things", Cost: 1, Status: 200})
	}
	return ok
}

// request is one write request transaction of ws: Attach first, then the handler (fn), then commit, or rollback when fn fails.
func request(en *ratelimit.Engine, d db.DB, ws uuid.UUID, fn func() error) error {
	return d.WithTx(bg, db.TxOptions{Workspace: ws, Retry: -1}, func(ctx context.Context, tx db.Tx) error {
		if err := en.Attach(ctx, tx); err != nil {
			return err
		}
		return fn()
	})
}

// Usage and charges of a request that rolled back are not lost: nothing is stored, the batch is kept, and the next committed request stores it once.
func TestRollbackKeepsUsageRetriable(t *testing.T) {
	e := startPG(t)
	clk := clock.Fake(time.Now())
	en, d := apiEngine(t, e, clk)
	admit(t, en, wsA, 3)
	if err := request(en, d, wsA, func() error { return errBoom }); !errors.Is(err, errBoom) {
		t.Fatalf("the handler error must be returned unchanged: %v", err)
	}
	if e.scalar(t, `SELECT (SELECT count(*) FROM api_usage_hourly) + (SELECT count(*) FROM rate_limit_buckets) + (SELECT count(*) FROM idempotency_keys)`) != 0 {
		t.Fatal("a rolled-back request left limiter state")
	}
	clk.Advance(30 * time.Second)
	if err := request(en, d, wsA, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := e.scalar(t, `SELECT requests FROM api_usage_hourly`); got != 3 {
		t.Fatalf("usage after rollback and retry: %d, want 3 once", got)
	}
	clk.Advance(30 * time.Second)
	if err := request(en, d, wsA, func() error { return nil }); err != nil || e.scalar(t, `SELECT requests FROM api_usage_hourly`) != 3 {
		t.Fatalf("a committed batch was stored again: %v", err)
	}
}

// Restart semantics with a FRESH pool, store and engine: a new instance reads the shared level at its first write transaction and honours it.
func TestFreshInstanceHonoursSharedLevel(t *testing.T) {
	e := startPG(t)
	clk := clock.Fake(time.Now())
	a, da := apiEngine(t, e, clk)
	if ok := admit(t, a, wsA, 6); ok != 6 {
		t.Fatalf("instance A admitted %d of 6", ok)
	}
	if err := request(a, da, wsA, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	da.DB.Close()
	b, db2 := apiEngine(t, e, clk)
	admit(t, b, wsA, 1) // a cold bucket is read by the first batch of its workspace, not before (no transaction yet)
	if err := request(b, db2, wsA, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if ok := admit(t, b, wsA, 10); ok != 3 {
		t.Fatalf("a fresh instance admitted %d more of a bucket of 10 that already holds 6 plus its own 1", ok)
	}
}

// A workspace whose transaction never comes does not wedge another one, and its work waits in its own batch until its own transaction flushes it.
func TestOtherWorkspaceDoesNotWedge(t *testing.T) {
	e := startPG(t)
	clk := clock.Fake(time.Now())
	en, d := apiEngine(t, e, clk)
	admit(t, en, wsA, 2)
	admit(t, en, wsB, 3)
	if err := request(en, d, wsA, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := e.scalar(t, `SELECT coalesce(sum(requests), 0) FROM api_usage_hourly WHERE workspace_id = $1`, wsB); got != 0 {
		t.Fatalf("workspace B was written by a transaction of A: %d", got)
	}
	if err := en.FlushWorkspace(bg, d, wsB); err != nil {
		t.Fatal(err)
	}
	if got := e.scalar(t, `SELECT sum(requests) FROM api_usage_hourly WHERE workspace_id = $1`, wsB); got != 3 {
		t.Fatalf("FlushWorkspace stored %d usage for B, want 3", got)
	}
}

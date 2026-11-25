//go:build dbtest

package usage_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

// killPool terminates the backend of the flush transaction (pg_terminate_backend from a second connection) once the counters, the receipt
// and the first crossing row are written and before commit: what the database keeps is what a crashed process would leave.
type killPool struct {
	db.DB
	admin *pgxpool.Pool
	armed atomic.Bool
	kills atomic.Int64
}

type killTx struct {
	db.Tx
	p   *killPool
	pid int
}

func (p *killPool) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	return p.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error {
		var pid int
		if err := tx.Raw().QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			return err
		}
		return fn(ctx, &killTx{tx, p, pid})
	})
}

func (t *killTx) Participant(key any, create func() any) any {
	return t.Tx.(db.Participating).Participant(key, create)
}
func (t *killTx) BeforeCommit(f func(context.Context) error) { t.Tx.(db.Participating).BeforeCommit(f) }

func (t *killTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	res := t.Tx.SendBatch(ctx, b)
	if strings.Contains(b.QueuedQueries[0].SQL, "INSERT INTO usage_events") && t.p.armed.Load() {
		t.p.kills.Add(1)
		_, _ = t.p.admin.Exec(context.Background(), `SELECT pg_terminate_backend($1)`, t.pid)
	}
	return res
}

// The backend of the flush is killed mid-transaction: nothing of it survives (counter, receipt, usage_events, outbox, audit), and the retry
// of the same batch lands everything exactly once.
func TestBackendKilledMidFlushLeavesNothingAndTheRetryLandsOnce(t *testing.T) {
	_, d, _ := newCrossSink(t)
	kp := &killPool{DB: mustOpen(t, d), admin: d.Pool()}
	s, err := usage.NewPgSink(kp, usage.WithCrossings(evDeps()))
	if err != nil {
		t.Fatal(err)
	}
	m := meterFor(t, s)
	m.Add(bg, wsA, "rule_evaluations", "", 100)
	kp.armed.Store(true) // every attempt, including the wrapper's own retries, loses its backend
	ferr := m.Flush(evCtx())
	t.Logf("flush err: %v kills %d", ferr, kp.kills.Load())
	if ferr == nil || kp.kills.Load() == 0 {
		t.Fatalf("the flush must fail after %d kills", kp.kills.Load())
	}
	kp.armed.Store(false)
	want(t, d, wsA, "idempotency_keys WHERE scope = 'usage.flush'", 0)
	want(t, d, wsA, "usage_counters", 0)
	want(t, d, wsA, "usage_events", 0)
	want(t, d, wsA, "outbox", 0)
	want(t, d, wsA, "audit_log", 0)
	for i := 0; i < 2; i++ { // a second flush after the retry is a no-op for the database
		if err := m.Flush(evCtx()); err != nil {
			t.Fatal(err)
		}
	}
	want(t, d, wsA, "usage_counters WHERE value = 100", 1)
	want(t, d, wsA, "usage_events", 3)
	want(t, d, wsA, "outbox", 3)
	want(t, d, wsA, "audit_log WHERE action = 'usage.limit_reached'", 1)
}

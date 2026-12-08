package ratelimit

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// A limiter failure never fails the request: the statements run inside a savepoint that is rolled back, and the batch stays for the next transaction.
func TestStoreFailureRollsBackToSavepointAndKeepsBatch(t *testing.T) {
	clk := clock.Fake(t0)
	st := newTxMem(clk)
	e := newTxEngine(t, clk, st, nil)
	admitN(t, e, wsA, 2)
	st.fail = errDown
	tx := st.newTx(wsA)
	_ = e.Attach(tx.ctx(), tx)
	tx.finish(t, true)
	if got := strings.Join(tx.stmts, "|"); got != "SAVEPOINT dq_limiter|ROLLBACK TO SAVEPOINT dq_limiter|RELEASE SAVEPOINT dq_limiter" {
		t.Fatalf("statements %q", got)
	}
	if !e.unhealthy() || len(e.txb) != 1 {
		t.Fatal("a failed flush must start the outage clock and keep the batch")
	}
	st.fail = nil
	clk.Advance(e.cfg.RetryLease + time.Second)
	tx = st.newTx(wsA)
	_ = e.Attach(tx.ctx(), tx)
	tx.finish(t, true)
	if e.unhealthy() || len(e.txb) != 0 {
		t.Fatal("the recovered flush did not clear the outage and the batch")
	}
}

// A batch the database refuses for good (stale, mismatching) is dropped and counted, never retried forever.
func TestStaleBatchIsDroppedAndCounted(t *testing.T) {
	clk := clock.Fake(t0)
	st := newTxMem(clk)
	e := newTxEngine(t, clk, st, nil)
	admitN(t, e, wsA, 2)
	st.fail = ErrStaleBatch
	tx := st.newTx(wsA)
	_ = e.Attach(tx.ctx(), tx)
	tx.finish(t, true)
	if len(e.txb) != 0 || e.Lost() == 0 {
		t.Fatalf("stale batch kept (%d) or not counted (%d)", len(e.txb), e.Lost())
	}
}

// The memory of unacknowledged batches is bounded: beyond MaxRetryBatches the oldest is dropped and counted.
func TestRetryBatchesAreBounded(t *testing.T) {
	clk := clock.Fake(t0)
	st := newTxMem(clk)
	e := newTxEngine(t, clk, st, func(c *Config) { c.MaxRetryBatches = 3 })
	for i := 0; i < 20; i++ {
		ws := uuid.New()
		admitN(t, e, ws, 1)
		tx := st.newTx(ws)
		_ = e.Attach(tx.ctx(), tx)
		tx.finish(t, false)
		clk.Advance(time.Second)
		if len(e.txb) > 3 {
			t.Fatalf("%d retry batches held, bound 3", len(e.txb))
		}
	}
	if e.Lost() == 0 {
		t.Fatal("evicted work must be counted")
	}
}

func TestAttachRefusals(t *testing.T) {
	clk := clock.Fake(t0)
	st := newTxMem(clk)
	e := newTxEngine(t, clk, st, nil)
	ro := &fakeTx{ws: wsA, write: false, st: st}
	if err := e.Attach(ro.ctx(), ro); !errors.Is(err, ErrOutsideTx) {
		t.Fatalf("read-only transaction: %v", err)
	}
	nows := &fakeTx{write: true, st: st}
	if err := e.Attach(nows.ctx(), nows); !errors.Is(err, ErrOutsideTx) {
		t.Fatalf("no workspace: %v", err)
	}
	if err := e.Attach(context.Background(), st.newTx(wsA)); !errors.Is(err, ErrOutsideTx) {
		t.Fatalf("no transaction in ctx: %v", err)
	}
	plain := newEngine(t, clk, newMem(clk), nil)
	tx := st.newTx(wsA)
	if err := plain.Attach(tx.ctx(), tx); !errors.Is(err, ErrOutsideTx) {
		t.Fatalf("an engine over a shared store: %v", err)
	}
	var tc db.Tx = struct{ db.Tx }{tx}
	if err := e.Attach(tx.ctx(), tc); !errors.Is(err, ErrNoHooks) {
		t.Fatalf("a transaction without hooks: %v", err)
	}
	both := Config{Store: newMem(clk), TxStore: st}
	if _, err := New(both); err == nil {
		t.Fatal("both stores accepted")
	}
}

// Admit never touches a TxStore and Attach registers once per transaction; no flush outside a transaction.
func TestTxEngineStaysOutOfTheStore(t *testing.T) {
	clk := clock.Fake(t0)
	st := newTxMem(clk)
	e := newTxEngine(t, clk, st, func(c *Config) { c.FlushAfter = 1 })
	admitN(t, e, wsA, 5)
	if st.calls != 0 {
		t.Fatalf("Admit called the store %d times", st.calls)
	}
	if err := e.Flush(context.Background()); !errors.Is(err, ErrOutsideTx) {
		t.Fatalf("Flush of pending work outside a transaction: %v", err)
	}
	tx := st.newTx(wsA)
	for i := 0; i < 3; i++ {
		_ = e.Attach(tx.ctx(), tx)
	}
	tx.finish(t, true)
	if st.calls != 1 {
		t.Fatalf("attached three times, sent %d batches", st.calls)
	}
	if err := e.Flush(context.Background()); err != nil {
		t.Fatalf("nothing pending, Flush must be quiet: %v", err)
	}
	if !slices.Contains(tx.stmts, "SAVEPOINT dq_limiter") {
		t.Fatal("the batch was not sent inside a savepoint")
	}
}

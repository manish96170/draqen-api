package ratelimit

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func admitN(t testing.TB, e *Engine, ws uuid.UUID, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := e.Admit(context.Background(), sub(ws), getRoute, 1); err != nil {
			t.Fatal(err)
		}
	}
}

func record(e *Engine, ws uuid.UUID, n int) {
	for i := 0; i < n; i++ {
		e.Record(UsageEvent{Workspace: ws, CredKind: "api_key", CredID: userU, Endpoint: "GET /x", Cost: 1, Status: 200})
	}
}

// A transaction sends only the buckets and usage rows of its own workspace; the other workspace waits for a transaction of its own.
func TestBatchesNeverMixWorkspaces(t *testing.T) {
	clk := clock.Fake(t0)
	st := newTxMem(clk)
	e := newTxEngine(t, clk, st, nil)
	admitN(t, e, wsA, 3)
	admitN(t, e, wsB, 5)
	record(e, wsA, 2)
	record(e, wsB, 4)
	tx := st.newTx(wsA)
	if err := e.Attach(tx.ctx(), tx); err != nil {
		t.Fatal(err)
	}
	tx.finish(t, true)
	for _, w := range st.spaces[0] {
		if w != wsA {
			t.Fatalf("workspace %s in the batch of %s", w, wsA)
		}
	}
	if len(st.inner.rows) != 1 || st.inner.rows[0].Workspace != wsA || st.inner.rows[0].Requests != 2 {
		t.Fatalf("usage sent: %+v", st.inner.rows)
	}
	if st.total(wsB) != 0 || st.total(wsA) == 0 {
		t.Fatalf("levels A %v B %v", st.total(wsA), st.total(wsB))
	}
	tx = st.newTx(wsB)
	_ = e.Attach(tx.ctx(), tx)
	tx.finish(t, true)
	if st.total(wsB) == 0 || len(st.inner.rows) != 2 {
		t.Fatalf("workspace B was not flushed by its own transaction: %v %+v", st.total(wsB), st.inner.rows)
	}
}

// A rolled-back request must not lose usage or charges: the batch survives, is resent with the SAME id and counts once.
func TestRollbackKeepsBatchAndReplayCountsOnce(t *testing.T) {
	clk := clock.Fake(t0)
	st := newTxMem(clk)
	e := newTxEngine(t, clk, st, nil)
	admitN(t, e, wsA, 4)
	record(e, wsA, 3)
	tx := st.newTx(wsA)
	_ = e.Attach(tx.ctx(), tx)
	tx.finish(t, false)
	if st.total(wsA) != 0 || len(st.inner.rows) != 0 {
		t.Fatal("a rolled-back transaction left an effect")
	}
	first := st.batches[0][0]
	clk.Advance(10 * time.Second)
	tx = st.newTx(wsA)
	_ = e.Attach(tx.ctx(), tx)
	tx.finish(t, true)
	if st.batches[1][0] != first {
		t.Fatalf("the retry used a new batch id %s, want %s", st.batches[1][0], first)
	}
	if len(st.inner.rows) != 1 || st.inner.rows[0].Requests != 3 {
		t.Fatalf("usage after rollback and retry: %+v", st.inner.rows)
	}
	before := st.total(wsA)
	clk.Advance(10 * time.Second)
	tx = st.newTx(wsA)
	_ = e.Attach(tx.ctx(), tx)
	tx.finish(t, true)
	if st.total(wsA) < before-1 || len(st.inner.rows) != 1 {
		t.Fatalf("an acknowledged batch was resent or applied twice: %v %v %+v", before, st.total(wsA), st.inner.rows)
	}
}

// The batch is forgotten only after the commit: a lease keeps a concurrent transaction from sending it, a passed lease allows the resend.
func TestAckOnlyAfterCommitAndLease(t *testing.T) {
	clk := clock.Fake(t0)
	st := newTxMem(clk)
	e := newTxEngine(t, clk, st, nil)
	admitN(t, e, wsA, 2)
	tx1, tx2 := st.newTx(wsA), st.newTx(wsA)
	_ = e.Attach(tx1.ctx(), tx1)
	_ = e.Attach(tx2.ctx(), tx2)
	tx1.finish(t, false)
	tx2.finish(t, true)
	if st.calls != 1 {
		t.Fatalf("a second transaction sent the batch inside its lease: %d calls", st.calls)
	}
	if len(e.txb) != 1 {
		t.Fatal("the batch of an uncommitted transaction was forgotten")
	}
	clk.Advance(e.cfg.RetryLease + time.Second)
	tx3 := st.newTx(wsA)
	_ = e.Attach(tx3.ctx(), tx3)
	tx3.finish(t, true)
	if len(e.txb) != 0 || st.calls != 2 {
		t.Fatalf("batch not acknowledged by a committed transaction: %d batches, %d calls", len(e.txb), st.calls)
	}
}

// Two transactions that sent the same batch (the lease passed) both commit: the second acknowledgement is a no-op and does not touch the local state again.
func TestSecondAcknowledgementOfTheSameBatchIsIgnored(t *testing.T) {
	clk := clock.Fake(t0)
	st := newTxMem(clk)
	e := newTxEngine(t, clk, st, func(c *Config) { c.RetryLease = time.Second })
	admitN(t, e, wsA, 2)
	tx1, tx2 := st.newTx(wsA), st.newTx(wsA)
	_ = e.Attach(tx1.ctx(), tx1)
	_ = e.Attach(tx2.ctx(), tx2)
	if err := tx1.RunBeforeCommit(tx1.ctx()); err != nil {
		t.Fatal(err)
	}
	clk.Advance(2 * time.Second)
	if err := tx2.RunBeforeCommit(tx2.ctx()); err != nil {
		t.Fatal(err)
	}
	if st.calls != 2 || st.batches[0][0] != st.batches[1][0] {
		t.Fatalf("the same batch must be sent twice with one id: %v", st.batches)
	}
	for _, h := range tx1.hooks {
		h(tx1.ctx())
	}
	e.noteFailure()
	for _, h := range tx2.hooks {
		h(tx2.ctx())
	}
	if !e.unhealthy() {
		t.Fatal("the second acknowledgement of an acknowledged batch was applied again")
	}
}

package ratelimit

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// TxStore is the store that works only inside a request transaction (APIStore); it is deliberately NOT a Store, so the timer path of an Engine (Store.Merge) can never reach its
// statements and lockorderlint can prove it. An Engine over one never calls the store from a timer or from Admit: the
// persisted state of ONE workspace leaves with a write transaction of that workspace (Attach), and what a transaction sends is forgotten only after that
// transaction COMMITS.
type TxStore interface {
	MergeTx(ctx context.Context, deltas []Delta) ([]Merged, error)
	AddUsageTx(ctx context.Context, rows []UsageRow) error
}

// ErrNoHooks: the transaction cannot host commit hooks (it is not a db.Participating transaction).
var ErrNoHooks = errors.New("ratelimit: the transaction cannot host a before-commit hook")

type attachKey struct{ e *Engine }

// txAttach is the state one transaction keeps for one Engine: the batch it sent and the levels the store answered (applied only after the commit).
type txAttach struct {
	b      *batch
	merged []Merged
	err    error
}

// Attach registers the flush of the workspace of tx, once per transaction (a second call is a no-op). Call it as the FIRST thing a read-write tenant
// transaction does, before the events unit exists: the hook then runs before the unit's seal (ops.next_sync_id, step 8 of the lock order), which is the
// place of the limiter in the order (steps 1 to 7, the limiter, step 8); lockorderlint refuses the statement anywhere else. At commit time the hook sends at
// most one batch (MaxTxItems deltas and rows of this workspace) inside a savepoint: a limiter failure never fails or poisons the request, it only leaves
// the batch for the next transaction. A batch is acknowledged by the OnCommit hook, so a rollback keeps it and the receipt of the database makes the resend
// count once. Per-workspace batches never mix workspaces, so every batch can be flushed by a transaction of its own workspace.
func (e *Engine) Attach(ctx context.Context, tx db.Tx) error {
	_, err := e.attach(ctx, tx, false)
	return err
}

func (e *Engine) attach(ctx context.Context, tx db.Tx, force bool) (*txAttach, error) {
	ti, ok := db.TxInfoFrom(ctx)
	if !e.txOnly || !ok || ti.Q == nil || !ti.Writes || ti.Workspace == uuid.Nil {
		return nil, ErrOutsideTx
	}
	p, ok := tx.(db.Participating)
	if !ok {
		return nil, ErrNoHooks
	}
	created := false
	st := p.Participant(attachKey{e}, func() any { created = true; return &txAttach{} }).(*txAttach)
	if created {
		ws := ti.Workspace
		p.BeforeCommit(func(ctx context.Context) error { return e.sendTx(ctx, ws, st, force) })
		tx.OnCommit(func(context.Context) { e.ackTx(ws, st) })
	}
	return st, nil
}

// FlushWorkspace sends the pending state of ws in a short transaction of its own (for read-only traffic, which opens no write transaction). It is
// the same path as Attach, forced regardless of the interval, and reports a store failure.
func (e *Engine) FlushWorkspace(ctx context.Context, d db.DB, ws uuid.UUID) error {
	var st *txAttach
	err := d.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) (err error) {
		st, err = e.attach(ctx, tx, true)
		return err
	})
	if err == nil && st != nil {
		err = st.err
	}
	return err
}

func (e *Engine) txOnlyFlush() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.txb) > 0 || len(e.usage) > 0 {
		return ErrOutsideTx
	}
	for _, b := range e.buckets {
		if b.persisted && b.pending != 0 {
			return ErrOutsideTx
		}
	}
	return nil
}

// Lost counts the deltas and usage rows of retry batches that were dropped (evicted beyond MaxRetryBatches, or refused for good as stale or mismatching).
func (e *Engine) Lost() int64 { return e.lost.Load() }

package ratelimit

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

func (e *Engine) sendTx(ctx context.Context, ws uuid.UUID, st *txAttach, force bool) error {
	b := e.takeTx(ws, force)
	if b == nil {
		return nil
	}
	ti, _ := db.TxInfoFrom(ctx)
	if err := savepoint(ctx, ti.Q, spSave); err != nil {
		return err
	}
	merged, err := e.storeTx(ctx, b)
	if err != nil {
		if rerr := savepoint(ctx, ti.Q, spRollback); rerr != nil {
			return rerr
		}
		st.err = err
		e.failTx(ctx, ws, b, err)
		return savepoint(ctx, ti.Q, spRelease)
	}
	if err := savepoint(ctx, ti.Q, spRelease); err != nil {
		return err
	}
	st.b, st.merged = b, merged
	return nil
}

func (e *Engine) storeTx(ctx context.Context, b *batch) ([]Merged, error) {
	merged, err := e.cfg.TxStore.MergeTx(ctx, b.deltas)
	if err == nil && len(merged) != len(b.deltas) {
		err = errors.New("ratelimit: store returned a short merge")
	}
	if err == nil && len(b.rows) > 0 {
		err = e.cfg.TxStore.AddUsageTx(ctx, b.rows)
	}
	return merged, err
}

// takeTx returns the batch this transaction sends: the unacknowledged one of the workspace once its lease passed, else a new one when the workspace is due
// (a cold bucket, FlushEvery since the last batch, or force).
func (e *Engine) takeTx(ws uuid.UUID, force bool) *batch {
	now := e.clk.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	b := e.txb[ws]
	if b == nil {
		if last, ok := e.txLast[ws]; ok && !force && now.Sub(last) < e.cfg.FlushEvery && !e.coldLocked(ws) {
			return nil
		}
		if b = e.collectWS(ws); b == nil {
			return nil
		}
		e.admitTxLocked(ws, b)
		e.txLast[ws] = now
	}
	if now.Before(b.leaseUntil) {
		return nil
	}
	b.leaseUntil = now.Add(e.cfg.RetryLease)
	return b
}

func (e *Engine) coldLocked(ws uuid.UUID) bool {
	for _, b := range e.buckets {
		if b.key.Workspace == ws && b.persisted && !b.loaded && !b.inflight {
			return true
		}
	}
	return false
}

// collectWS snapshots the persisted state of ONE workspace, at most MaxTxItems deltas and rows; the rest waits for the next batch.
func (e *Engine) collectWS(ws uuid.UUID) *batch {
	b := &batch{id: ids.New().String()}
	for _, lb := range e.buckets {
		if len(b.deltas) < MaxTxItems && lb.key.Workspace == ws && lb.persisted && !lb.inflight && (lb.pending != 0 || lb.touched || !lb.loaded) {
			b.deltas = append(b.deltas, Delta{Key: lb.key, Cost: lb.pending, Capacity: lb.cap, Batch: b.id})
			lb.pending, lb.touched, lb.inflight = 0, false, true
		}
	}
	for k, r := range e.usage {
		if len(b.rows) < MaxTxItems && k.ws == ws {
			r := *r
			r.Batch = b.id
			b.rows = append(b.rows, r)
			delete(e.usage, k)
		}
	}
	if len(b.deltas) == 0 && len(b.rows) == 0 {
		return nil
	}
	return b
}

// admitTxLocked stores a new batch; beyond MaxRetryBatches the oldest one is dropped (counted in Lost), so the memory of unacknowledged work is bounded.
func (e *Engine) admitTxLocked(ws uuid.UUID, b *batch) {
	if len(e.txb) >= e.cfg.MaxRetryBatches {
		var oldest uuid.UUID
		var at time.Time
		for w, o := range e.txb {
			if at.IsZero() || o.leaseUntil.Before(at) {
				oldest, at = w, o.leaseUntil
			}
		}
		e.dropTxLocked(oldest)
	}
	e.txb[ws] = b
}

func (e *Engine) dropTxLocked(ws uuid.UUID) {
	b := e.txb[ws]
	delete(e.txb, ws)
	if b == nil {
		return
	}
	e.lost.Add(int64(len(b.deltas) + len(b.rows)))
	for _, d := range b.deltas {
		if lb, ok := e.buckets[d.Key.local()]; ok {
			lb.inflight = false
		}
	}
}

func (e *Engine) failTx(ctx context.Context, ws uuid.UUID, b *batch, err error) {
	e.noteFailure()
	e.count(ctx, "ratelimit.flush_failed")
	if errors.Is(err, ErrStaleBatch) || errors.Is(err, ErrBatchMismatch) || errors.Is(err, ErrInvalid) {
		e.mu.Lock()
		if e.txb[ws] == b {
			e.dropTxLocked(ws)
		}
		e.mu.Unlock()
		e.count(ctx, "ratelimit.batch_dropped")
	}
}

// ackTx runs after the transaction committed: the batch it sent is applied for good and its levels refresh the local buckets.
func (e *Engine) ackTx(ws uuid.UUID, st *txAttach) {
	if st.b == nil {
		return
	}
	e.mu.Lock()
	if st.b.acked {
		e.mu.Unlock()
		return
	}
	st.b.acked = true
	if e.txb[ws] == st.b {
		delete(e.txb, ws)
	}
	e.mu.Unlock()
	e.applyMerged(st.merged)
}

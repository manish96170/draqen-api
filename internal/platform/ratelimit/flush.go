package ratelimit

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ids"
)

// batch is one flush attempt. It keeps its id until the store acknowledges it, so a commit whose reply was lost is never charged twice (M04).
type batch struct {
	id      string
	deltas  []Delta
	rows    []UsageRow
	applied bool // the merge was acknowledged and applied locally
	// per-workspace batch of a TxStore (flush_tx.go)
	leaseUntil time.Time
	acked      bool
}

// Settle corrects the complexity bucket by actual - estimate after the handler (refunds allowed, floor 0). It never blocks on the store.
func (e *Engine) Settle(ctx context.Context, s Subject, actual, estimate float64) {
	diff := actual - estimate
	if math.IsNaN(diff) || math.IsInf(diff, 0) || diff == 0 {
		return
	}
	now := e.clk.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	kid := s.KeyID
	if kid == "" {
		kid = unknownKey
	}
	for _, name := range []string{"complexity", keyDim("complexity", kid)} {
		b, ok := e.buckets[BucketKey{s.Workspace, s.Kind, s.ID, name}.local()]
		if !ok {
			continue
		}
		b.level, b.touched = math.Max(0, b.leaked(now, b.cap)+diff), true
		b.advance(now)
		if b.persisted {
			b.pending += diff
		}
	}
}

func (e *Engine) collect() *batch {
	e.mu.Lock()
	defer e.mu.Unlock()
	b := &batch{id: ids.New().String()}
	e.unsent = 0
	for _, lb := range e.buckets {
		if lb.persisted && (lb.pending != 0 || lb.touched || !lb.loaded) {
			b.deltas = append(b.deltas, Delta{Key: lb.key, Cost: lb.pending, Capacity: lb.cap, Batch: b.id})
			lb.pending, lb.touched, lb.inflight = 0, false, true
		}
	}
	for _, r := range e.usage {
		r := *r
		r.Batch = b.id
		b.rows = append(b.rows, r)
	}
	e.usage = map[usageKey]*UsageRow{}
	if len(b.deltas) == 0 && len(b.rows) == 0 && e.failAt.IsZero() {
		return nil
	}
	return b
}

// Flush merges the local deltas and usage rows into the store and refreshes the local levels from the merged ones. A batch the store has
// not acknowledged is resent unchanged (same id) before any new work is taken, and new work is then sent until nothing is pending (bounded
// by maxDrain rounds and ctx), so a nil return means everything pending when it ended is stored. A failed usage write is an error and a
// metric, never hidden. A merge success clears the outage clock. One flush runs at a time; every store call has a deadline.
func (e *Engine) Flush(ctx context.Context) error {
	if e.txOnly {
		return e.txOnlyFlush()
	}
	e.flushMu.Lock()
	defer e.flushMu.Unlock()
	for round := 0; round < maxDrain; round++ {
		more, err := e.flushOnce(ctx)
		if err != nil || !more {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return errors.New("ratelimit: work kept arriving while draining")
}

const maxDrain = 16

func (e *Engine) flushOnce(ctx context.Context) (bool, error) {
	if e.retry == nil {
		e.retry = e.collect()
	}
	b := e.retry
	if b == nil {
		return false, nil
	}
	if !b.applied {
		sctx, cancel := context.WithTimeout(ctx, e.cfg.StoreTimeout)
		merged, err := e.cfg.Store.Merge(sctx, b.deltas)
		cancel()
		if err == nil && len(merged) != len(b.deltas) {
			err = errors.New("ratelimit: store returned a short merge")
		}
		if err != nil {
			e.noteFailure()
			return false, err
		}
		e.applyMerged(merged)
		b.applied = true
	}
	if len(b.rows) > 0 {
		sctx, cancel := context.WithTimeout(ctx, e.cfg.StoreTimeout)
		err := e.cfg.Store.AddUsage(sctx, b.rows)
		cancel()
		if err != nil {
			e.count(ctx, "ratelimit.usage_flush_failed")
			return false, err
		}
	}
	e.retry = nil
	return true, nil
}

func (e *Engine) noteFailure() {
	now := e.clk.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failAt.IsZero() {
		e.failAt = now
	}
}

func (e *Engine) applyMerged(merged []Merged) {
	now := e.clk.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.failAt = time.Time{}
	for _, m := range merged {
		if b, ok := e.buckets[m.Key.local()]; ok {
			b.level, b.at, b.loaded, b.inflight = m.Level+b.pending, m.At, true, false
			if m.At.IsZero() {
				b.at = now
			}
		}
	}
}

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
	merged  []Merged
	applied bool // the merge was acknowledged and applied locally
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
	b, ok := e.buckets[BucketKey{s.Workspace, s.Kind, s.ID, keyDim("complexity", s.KeyID)}.local()]
	if !ok {
		b, ok = e.buckets[BucketKey{s.Workspace, s.Kind, s.ID, "complexity"}.local()]
	}
	if !ok {
		return
	}
	b.level, b.touched = math.Max(0, b.leaked(now, b.cap)+diff), true
	b.advance(now)
	if b.persisted {
		b.pending += diff
	}
}

func (e *Engine) collect() *batch {
	e.mu.Lock()
	defer e.mu.Unlock()
	b := &batch{id: ids.New().String()}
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
// not acknowledged is resent unchanged (same id) before any new work is taken, and its outcome is returned: a failed usage write is an error
// and a metric as well, never hidden. A merge success clears the outage clock. One flush runs at a time; every store call has a deadline.
func (e *Engine) Flush(ctx context.Context) error {
	e.flushMu.Lock()
	defer e.flushMu.Unlock()
	if e.retry == nil {
		e.retry = e.collect()
	}
	b := e.retry
	if b == nil {
		return nil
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
			return err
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
			return err
		}
	}
	e.retry = nil
	return nil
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

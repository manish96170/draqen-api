package ratelimit

import (
	"context"
	"errors"
	"math"
	"time"
)

// Settle corrects the complexity bucket by actual - estimate after the handler (refunds allowed, floor 0). It never blocks on the store.
func (e *Engine) Settle(ctx context.Context, s Subject, actual, estimate float64) {
	diff := actual - estimate
	if math.IsNaN(diff) || math.IsInf(diff, 0) || diff == 0 {
		return
	}
	now := e.clk.Now()
	k := BucketKey{s.Workspace, s.Kind, s.ID, "complexity"}
	e.mu.Lock()
	defer e.mu.Unlock()
	b, ok := e.buckets[k.local()]
	if !ok {
		return
	}
	b.level, b.at = math.Max(0, b.leaked(now, b.cap)+diff), now
	if b.persisted {
		b.pending += diff
	}
}

// Flush merges the local deltas and usage rows into the store and refreshes the local levels from the merged ones. Failed work is put
// back (bounded by the same limits) and the outage clock starts; a success clears it. One flush runs at a time.
func (e *Engine) Flush(ctx context.Context) error {
	e.flushMu.Lock()
	defer e.flushMu.Unlock()
	e.mu.Lock()
	var deltas []Delta
	taken := map[string]float64{}
	for lk, b := range e.buckets {
		if b.persisted && b.pending != 0 {
			deltas = append(deltas, Delta{b.key, b.pending, b.cap})
			taken[lk], b.pending = b.pending, 0
		}
	}
	rows := make([]UsageRow, 0, len(e.usage))
	for _, r := range e.usage {
		rows = append(rows, *r)
	}
	e.usage = map[usageKey]*UsageRow{}
	probe := !e.failAt.IsZero()
	e.mu.Unlock()
	if len(deltas) == 0 && len(rows) == 0 && !probe {
		return nil
	}
	merged, err := e.cfg.Store.Merge(ctx, deltas)
	if err == nil && len(merged) != len(deltas) {
		err = errors.New("ratelimit: store returned a short merge")
	}
	if err == nil && len(rows) > 0 {
		if uerr := e.cfg.Store.AddUsage(ctx, rows); uerr != nil {
			e.requeueUsage(rows)
			e.count(ctx, "ratelimit.usage_flush_failed")
		}
	} else if err != nil {
		e.requeueUsage(rows)
	}
	e.settleFlush(merged, taken, err)
	return err
}

func (e *Engine) settleFlush(merged []Merged, taken map[string]float64, err error) {
	now := e.clk.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if err != nil {
		for lk, v := range taken {
			if b, ok := e.buckets[lk]; ok {
				b.pending += v
			}
		}
		if e.failAt.IsZero() {
			e.failAt = now
		}
		return
	}
	e.failAt = time.Time{}
	for _, m := range merged {
		if b, ok := e.buckets[m.Key.local()]; ok {
			b.level, b.at = m.Level+b.pending, m.At
			if m.At.IsZero() {
				b.at = now
			}
		}
	}
	for lk, b := range e.buckets {
		if b.pending == 0 && b.leaked(now, b.cap) == 0 {
			delete(e.buckets, lk)
		}
	}
}

func (e *Engine) requeueUsage(rows []UsageRow) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range rows {
		k := usageKey{r.Workspace, r.Hour, r.CredKind, r.CredID, r.Endpoint, r.UserID}
		if cur, ok := e.usage[k]; ok {
			cur.Requests, cur.Cost, cur.Throttled, cur.Errors = cur.Requests+r.Requests, cur.Cost+r.Cost, cur.Throttled+r.Throttled, cur.Errors+r.Errors
			cur.MaxCost = max(cur.MaxCost, r.MaxCost)
		} else if len(e.usage) < e.cfg.MaxUsageRows {
			r := r
			e.usage[k] = &r
		} else {
			e.dropped.Add(1)
		}
	}
}

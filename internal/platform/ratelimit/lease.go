package ratelimit

import (
	"context"
	"time"
)

// warm acquires the lease of every persisted bucket this request needs that this instance has not read yet: one bounded zero-cost Merge
// (a read) so a fresh or restarted instance starts from the shared level and not from an empty bucket (B01; F19 8.4, R2-X6). A failed
// read starts the outage clock and the request is served by the failure policy (RULE-47); further reads wait one flush interval. A bucket
// that stays unread is read by the next Flush.
func (e *Engine) warm(ctx context.Context, dims []dim) {
	if e.txOnly {
		return // a cold bucket is read by the zero-cost delta of its first batch (flush_tx.go)
	}
	need := e.missing(dims)
	if len(need) == 0 {
		return
	}
	now := e.clk.Now()
	e.mu.Lock()
	skip := !e.loading.IsZero() && now.Sub(e.loading) < e.cfg.FlushEvery
	e.mu.Unlock()
	if skip {
		return
	}
	sctx, cancel := context.WithTimeout(ctx, e.cfg.StoreTimeout)
	merged, err := e.cfg.Store.Merge(sctx, need)
	cancel()
	e.mu.Lock()
	defer e.mu.Unlock()
	if err != nil || len(merged) != len(need) {
		e.loading = now
		if e.failAt.IsZero() {
			e.failAt = now
		}
		return
	}
	e.loading = time.Time{}
	for _, d := range need {
		e.pinned[d.Key.local()] = true
	}
	defer clear(e.pinned)
	for i, m := range merged {
		if b := e.getLocked(need[i].Key, need[i].Capacity, now); b != nil && !b.loaded {
			b.level, b.at, b.loaded = m.Level+b.pending, m.At, true
			if m.At.IsZero() {
				b.at = now
			}
		}
	}
}

func (e *Engine) missing(dims []dim) []Delta {
	e.mu.Lock()
	defer e.mu.Unlock()
	var need []Delta
	for _, d := range dims {
		if !persistedKind(d.key.Kind) {
			continue
		}
		if b, ok := e.buckets[d.key.local()]; !ok || !b.loaded {
			need = append(need, Delta{Key: d.key, Capacity: d.cap})
		}
	}
	return need
}

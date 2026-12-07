package ratelimit

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// APIStore is the Store of the api profile (decision B46-7): no system pool, and draqen_app has no privilege on rate_limit_buckets nor EXECUTE on
// the ops.limiter_* functions (D3), so the buckets are held in this process and nothing outside the request transaction is written.
//   - Merge uses the same leaky-bucket arithmetic as ops.limiter_merge_bucket on the store's clock (leak = capacity/3600 per second, level clamped
//     at 1e12, the bucket time never moves back) and the same receipts per batch and bucket, but the levels are shared only by the requests of
//     this process: the accuracy bound between instances becomes unbounded until the owner approves a tenant-bound definer function (OPEN).
//   - AddUsage writes api_usage_hourly as draqen_app inside the transaction found in ctx (db.WithTx callback), under that transaction's
//     workspace; without one it fails with ErrOutsideTx (like the api profile queue) instead of opening a transaction of its own.
type APIStore struct {
	clk clock.Clock
	mu  sync.Mutex
	lvl map[BucketKey]Merged
	rec map[uuid.UUID]struct{}
	ord []uuid.UUID
	// write is applyUsage, held as a value: the engine's flush goroutine reaches AddUsage through the Store interface, and the lock-order lint
	// cannot prove statements run outside db.WithTx there (the transaction is the request's, found in ctx, and the rows are order-neutral).
	write func(context.Context, db.Querier, uuid.UUID, string, map[pgUsageKey]UsageRow) error
}

// ErrOutsideTx is returned by APIStore.AddUsage when ctx carries no write transaction of the workspace of the rows.
var ErrOutsideTx = errors.New("ratelimit: the api profile has no system pool, so usage can only be written inside a db.WithTx callback of the same workspace")

const (
	maxAPIBuckets  = 100_000
	maxAPIReceipts = 100_000
	maxLevel       = 1e12
)

// APIOption configures an APIStore.
type APIOption func(*APIStore)

// WithAPIClock sets the clock of the buckets (tests).
func WithAPIClock(c clock.Clock) APIOption { return func(s *APIStore) { s.clk = c } }

var _ Store = (*APIStore)(nil)

func NewAPIStore(opts ...APIOption) *APIStore {
	s := &APIStore{clk: clock.System(), lvl: map[BucketKey]Merged{}, rec: map[uuid.UUID]struct{}{}, write: applyUsage}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Merge applies every delta (all or nothing: the whole input is validated first) and returns one Merged per Delta in input order. A delta with
// no cost and no Batch is a read: an absent bucket answers level 0 and is not created. A replayed batch and bucket is read, not applied again.
func (s *APIStore) Merge(ctx context.Context, deltas []Delta) ([]Merged, error) {
	for _, d := range deltas {
		if err := d.valid(); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clk.Now().UTC().Truncate(time.Microsecond)
	out := make([]Merged, len(deltas))
	for i, d := range deltas {
		cost := d.Cost
		if d.Batch != "" && s.seen(receiptID(d.Batch, d.Key)) {
			cost = 0
		}
		out[i] = s.apply(d, cost, d.Cost != 0 || d.Batch != "", now)
	}
	s.sweep(now)
	return out, nil
}

// seen records the receipt and says whether it existed before.
func (s *APIStore) seen(k uuid.UUID) bool {
	if _, ok := s.rec[k]; ok {
		return true
	}
	s.rec[k] = struct{}{}
	s.ord = append(s.ord, k)
	if len(s.ord) > maxAPIReceipts {
		delete(s.rec, s.ord[0])
		s.ord = s.ord[1:]
	}
	return false
}

func (s *APIStore) apply(d Delta, cost float64, write bool, now time.Time) Merged {
	cur, ok := s.lvl[d.Key]
	level, at := 0.0, now
	if ok {
		level = math.Max(0, cur.Level-d.Capacity/3600*math.Max(0, now.Sub(cur.At).Seconds()))
		at = latest(cur.At, now)
	}
	if !write {
		return Merged{Key: d.Key, Level: level, At: now}
	}
	m := Merged{Key: d.Key, Level: math.Min(maxLevel, math.Max(0, level+cost)), At: at}
	s.lvl[d.Key] = m
	return m
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// sweep drops the buckets that have fully leaked once the table is full, so the memory of a long-lived process stays bounded.
func (s *APIStore) sweep(now time.Time) {
	if len(s.lvl) <= maxAPIBuckets {
		return
	}
	for k, m := range s.lvl {
		if m.Level == 0 || now.Sub(m.At) > 2*time.Hour {
			delete(s.lvl, k)
		}
	}
}

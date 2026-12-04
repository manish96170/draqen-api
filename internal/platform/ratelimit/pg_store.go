package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// PgStore is the Postgres Store. Buckets are reached only through ops.limiter_merge_bucket and ops.limiter_read_bucket on the system pool
// (draqen_system has no privilege on rate_limit_buckets); usage rows are written per workspace as draqen_app under that workspace's context.
// One system transaction merges every bucket of a flush: the bucket locks are taken first in one sorted order, so two flushes of overlapping
// bucket sets never deadlock, and the receipts of a replayed Batch commit with their effect (pg_store_receipt.go).
type PgStore struct {
	d       db.DB
	clk     clock.Clock
	dropped atomic.Int64
	skewed  atomic.Int64
	opaque  bool
	onDrop  func(n int)
	onSkew  func(n int)
}

// Dropped counts the deltas and usage rows of UUIDv7 batches older than MaxBatchAge that were not applied, counted when the call that resolved
// them was acknowledged (a failed call counts nothing). Such a batch is stale: its receipt may be gone, so applying it could count it twice, and it
// is answered as a replay so the engine moves on. A stale batch that still has its receipt was applied and is not counted. What is counted is
// "stale and no receipt": either never applied (lost) or applied with its receipt since purged, so it is an UPPER BOUND of the loss, and repeated
// replays of the same one count each time. WithPgOnDrop reports it; wiring it to a metric and an alarm is a proposal awaiting owner.
func (s *PgStore) Dropped() int64 { return s.dropped.Load() }

// Skewed counts the deltas and usage rows of UUIDv7 batches dated more than MaxClockSkew ahead of the store clock, applied all the same (work behind
// them must not wait for a clock that may never catch up), counted on acknowledgement. It is the clock-skew alarm. Residual risk, owner proposal: such
// a batch replayed after its receipt is purged (24 hours of continuous failure after an unknown outcome) is applied again.
func (s *PgStore) Skewed() int64 { return s.skewed.Load() }

func (s *PgStore) acknowledge(dropped, skewed int) {
	if dropped > 0 {
		s.dropped.Add(int64(dropped))
		if s.onDrop != nil {
			s.onDrop(dropped)
		}
	}
	if skewed > 0 {
		s.skewed.Add(int64(skewed))
		if s.onSkew != nil {
			s.onSkew(skewed)
		}
	}
}

// ErrInvalid is returned for input the store refuses before it reaches the database (the engine keeps and retries a refused batch, so
// callers validate with the same bounds: 06 13.8, 13.10).
var ErrInvalid = errors.New("ratelimit: invalid store input")

// PgOption configures a PgStore.
type PgOption func(*PgStore)

// WithPgOnDrop sets a callback that receives the number of stale deltas and rows without a receipt of every acknowledged call (see Dropped).
func WithPgOnDrop(fn func(n int)) PgOption { return func(s *PgStore) { s.onDrop = fn } }

// WithPgOnSkew sets a callback that receives the number of clock-skewed deltas and rows of every acknowledged call (see Skewed).
func WithPgOnSkew(fn func(n int)) PgOption { return func(s *PgStore) { s.onSkew = fn } }

// WithOpaqueBatchIDs accepts batch ids that are not UUIDv7 (tests, conformance). Such an id has no age: it dedupes only while its receipt row exists,
// and a replay after the inbox partition is dropped is applied again. Production uses ids.New (UUIDv7), the default.
func WithOpaqueBatchIDs() PgOption { return func(s *PgStore) { s.opaque = true } }

// WithPgClock sets the clock that ages batches (tests).
func WithPgClock(c clock.Clock) PgOption { return func(s *PgStore) { s.clk = c } }

// NewPgStore needs a db.DB with a system pool (ProfileWorker or ProfileScheduler) and an app pool.
func NewPgStore(d db.DB, opts ...PgOption) (*PgStore, error) {
	if d == nil {
		return nil, errors.New("ratelimit: PgStore needs a db.DB")
	}
	s := &PgStore{d: d, clk: clock.System()}
	for _, o := range opts {
		o(s)
	}
	return s, nil
}

func (s *PgStore) system(ctx context.Context, fn func(context.Context, db.Tx) error) error {
	return s.d.WithTx(db.WithoutTxFence(ctx), db.TxOptions{System: true}, fn)
}

// classify decides what a batch id allows. stale: a UUIDv7 older than MaxBatchAge (never applied again). skewed: dated more than MaxClockSkew ahead
// (applied, counted). An id that is not a UUIDv7 is refused unless WithOpaqueBatchIDs. For an id inside both bounds the receipt outlives the id:
// MaxBatchAge plus MaxClockSkew is below the 24 hour minimum retention of consumer_inbox (U85, UNVERIFIED).
func (s *PgStore) classify(batch string) (stale, skewed bool, err error) {
	if batch == "" {
		return false, false, nil
	}
	id, perr := uuid.Parse(batch)
	if perr != nil || id.Version() != 7 {
		if s.opaque {
			return false, false, nil
		}
		return false, false, invalid("a batch id must be a UUIDv7")
	}
	sec, nsec := id.Time().UnixTime()
	age := s.clk.Now().Sub(time.Unix(sec, nsec))
	return age > MaxBatchAge, -age > MaxClockSkew, nil
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

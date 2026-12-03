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
}

// Dropped counts the deltas and usage rows of batches the store resolved without applying them: a UUIDv7 batch older than MaxBatchAge or dated beyond MaxClockSkew
// ahead. Its receipt may be gone or may never expire, so applying it could count it twice; it is dropped (loses rather than double counts) and
// answered as a replay, so the engine moves on and later work is never blocked behind it. Wire it to a metric (proposal awaiting owner).
func (s *PgStore) Dropped() int64 { return s.dropped.Load() }

var (
	_ Store    = (*PgStore)(nil)
	_ Reserver = (*PgStore)(nil)
)

// ErrInvalid is returned for input the store refuses before it reaches the database (the engine keeps and retries a refused batch, so
// callers validate with the same bounds: 06 13.8, 13.10).
var ErrInvalid = errors.New("ratelimit: invalid store input")

// PgOption configures a PgStore.
type PgOption func(*PgStore)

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

// untrusted reports a UUIDv7 batch (ids.New) whose time puts it outside what a receipt can still answer; a string that is not one has no time.
// Opaque ids are accepted: they dedupe for as long as their receipt row exists (the retention of consumer_inbox, at least 24 hours).
func (s *PgStore) untrusted(batch string) bool {
	id, err := uuid.Parse(batch)
	if err != nil || id.Version() != 7 {
		return false
	}
	sec, nsec := id.Time().UnixTime()
	age := s.clk.Now().Sub(time.Unix(sec, nsec))
	if age > MaxBatchAge || -age > MaxClockSkew {
		s.dropped.Add(1)
		return true
	}
	return false
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

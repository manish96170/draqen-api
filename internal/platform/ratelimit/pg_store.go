package ratelimit

import (
	"context"
	"errors"
	"fmt"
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
	d   db.DB
	clk clock.Clock
}

var (
	_ Store    = (*PgStore)(nil)
	_ Reserver = (*PgStore)(nil)
)

// ErrInvalid is returned for input the store refuses before it reaches the database (the engine keeps and retries a refused batch, so
// callers validate with the same bounds: 06 13.8, 13.10).
var ErrInvalid = errors.New("ratelimit: invalid store input")

// ErrBatchExpired: the batch is older than the receipt horizon, so a replay could be counted twice. It is refused instead.
var ErrBatchExpired = errors.New("ratelimit: batch older than the receipt horizon, refused (it could be counted twice)")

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

// batchExpired reads the time of a UUIDv7 batch id (ids.New): a string that is not one has no age and is never refused.
func (s *PgStore) batchExpired(batch string) bool {
	id, err := uuid.Parse(batch)
	if err != nil || id.Version() != 7 {
		return false
	}
	sec, nsec := id.Time().UnixTime()
	return s.clk.Now().Sub(time.Unix(sec, nsec)) > MaxBatchAge
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

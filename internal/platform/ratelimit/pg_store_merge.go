package ratelimit

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type pgStep struct {
	i       int       // index of the delta
	stale   uuid.UUID // the receipt to look for when the batch is stale: found means applied, not a loss
	lock    int64
	write   bool
	receipt uuid.UUID // the receipt of this batch and bucket, nil without a batch
	stmt    pgStmt
}

func (s *PgStore) plan(deltas []Delta) (steps []pgStep, skewed int, err error) {
	steps = make([]pgStep, len(deltas))
	for i, d := range deltas {
		if err := d.valid(); err != nil {
			return nil, 0, err
		}
		stale, skew, err := s.classify(d.Batch)
		if err != nil {
			return nil, 0, err
		}
		st := pgStep{i: i, lock: d.Key.lockID(), write: d.Cost != 0 || d.Batch != "", stmt: pgStmt{kMerge, mergeArgs(d)}}
		if d.Batch != "" {
			st.receipt = receiptID(d.Batch, d.Key)
		}
		if skew {
			skewed++
		}
		if stale {
			st.stale = st.receipt
		}
		if !st.write || stale { // a read (the lease of a cold bucket), or a stale batch that is dropped: no lock and no write
			st.write, st.receipt, st.stmt = false, uuid.Nil, pgStmt{kRead, d.Key.sqlKey()}
		}
		steps[i] = st
	}
	return steps, skewed, nil
}

// Merge applies every delta in one system transaction (all or nothing) and returns one Merged per Delta in input order. A delta with no cost
// and no Batch is a read (the lease of a cold bucket) and returns level 0 and a zero time for an absent bucket. Round trip one takes the
// bucket locks in ascending order and claims the receipt of each batch and bucket; round trip two merges the new ones and only reads the
// replayed ones. A stale batch is read and not applied; it is counted in Dropped once acknowledged unless its receipt shows it was applied.
func (s *PgStore) Merge(ctx context.Context, deltas []Delta) ([]Merged, error) {
	out := make([]Merged, len(deltas))
	if len(deltas) == 0 {
		return out, nil
	}
	steps, skewed, err := s.plan(deltas)
	lost := 0
	if err != nil {
		return nil, err
	}
	err = s.system(ctx, func(ctx context.Context, tx db.Tx) error {
		var locks []int64
		var claims []uuid.UUID
		for _, st := range steps {
			if st.write {
				locks = append(locks, st.lock)
			}
			if st.receipt != uuid.Nil && !slices.Contains(claims, st.receipt) { // the same batch and bucket twice: claimed once, applied once
				claims = append(claims, st.receipt)
			}
		}
		fresh, err := lockAndClaim(ctx, tx, locks, claims)
		if err != nil {
			return err
		}
		if lost, err = countLost(ctx, tx, steps); err != nil {
			return err
		}
		stmts := make([]pgStmt, len(steps))
		for j, st := range steps {
			stmts[j] = st.stmt
			if st.receipt != uuid.Nil {
				if !fresh[st.receipt] { // applied before, or earlier in this call
					stmts[j] = pgStmt{kRead, deltas[st.i].Key.sqlKey()}
				}
				delete(fresh, st.receipt)
			}
		}
		res, err := queryAll(ctx, tx, stmts)
		if err != nil {
			return err
		}
		for j, st := range steps {
			out[st.i] = Merged{Key: deltas[st.i].Key, Level: res[j].level, At: utc(res[j].at)}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.acknowledge(lost, skewed)
	return out, nil
}

func utc(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC()
}

// countLost is the number of stale deltas that have no receipt.
func countLost(ctx context.Context, tx db.Tx, steps []pgStep) (int, error) {
	var ids []uuid.UUID
	for _, st := range steps {
		if st.stale != uuid.Nil {
			ids = append(ids, st.stale)
		}
	}
	have, err := receiptsPresent(ctx, tx, ids)
	if err != nil {
		return 0, err
	}
	lost := 0
	for _, st := range steps {
		if st.stale != uuid.Nil && !have[st.stale] {
			lost++
		}
	}
	return lost, nil
}

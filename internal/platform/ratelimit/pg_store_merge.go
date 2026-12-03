package ratelimit

import (
	"context"
	"sort"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type pgStep struct {
	i     int // index of the delta
	lock  int64
	write bool
	batch string
	stmt  pgStmt
}

func (s *PgStore) plan(deltas []Delta) ([]pgStep, error) {
	steps := make([]pgStep, len(deltas))
	for i, d := range deltas {
		if err := d.valid(); err != nil {
			return nil, err
		}
		if s.batchExpired(d.Batch) {
			return nil, ErrBatchExpired
		}
		st := pgStep{i: i, lock: d.Key.lockID(), write: d.Cost != 0 || d.Batch != "", batch: d.Batch, stmt: pgStmt{kMerge, mergeArgs(d)}}
		if !st.write { // zero cost and no batch: a read (the lease of a cold bucket), no lock and no write
			st.stmt = pgStmt{kRead, d.Key.sqlKey()}
		}
		steps[i] = st
	}
	return steps, nil
}

// Merge applies every delta in one system transaction (all or nothing) and returns one Merged per Delta in input order. A delta with no cost
// and no Batch is a read (the lease of a cold bucket) and returns level 0 and a zero time for an absent bucket. Round trip one takes the
// bucket locks in ascending order and claims the receipt of each batch; round trip two merges the new batches and only reads the replayed ones.
func (s *PgStore) Merge(ctx context.Context, deltas []Delta) ([]Merged, error) {
	out := make([]Merged, len(deltas))
	if len(deltas) == 0 {
		return out, nil
	}
	steps, err := s.plan(deltas)
	if err != nil {
		return nil, err
	}
	err = s.system(ctx, func(ctx context.Context, tx db.Tx) error {
		var locks []int64
		byBatch := map[string][]BucketKey{}
		for _, st := range steps {
			if st.write {
				locks = append(locks, st.lock)
			}
			if st.batch != "" {
				byBatch[st.batch] = append(byBatch[st.batch], deltas[st.i].Key)
			}
		}
		names := make([]string, 0, len(byBatch))
		for b := range byBatch {
			names = append(names, b)
		}
		sort.Strings(names)
		claims := make([]uuidArg, len(names))
		for i, b := range names {
			claims[i] = receiptID(b, byBatch[b])
		}
		fresh, err := lockAndClaim(ctx, tx, locks, claims)
		if err != nil {
			return err
		}
		replayed := map[string]bool{}
		for i, b := range names {
			replayed[b] = !fresh[i]
		}
		stmts := make([]pgStmt, len(steps))
		for j, st := range steps {
			stmts[j] = st.stmt
			if st.batch != "" && replayed[st.batch] {
				stmts[j] = pgStmt{kRead, deltas[st.i].Key.sqlKey()}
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
	return out, nil
}

func utc(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC()
}

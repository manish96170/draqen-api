package ratelimit

import (
	"context"
	"math"
	"sort"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Reserver is the atomic slice reservation of F19 8.4 (R2-B01), an ADDITIVE capability next to Store (Store and every implementer of it are
// unchanged; a caller asserts for it). Reserve grants each instance a share of the room left in a bucket: it reads the leaked level and adds
// the grant in one transaction under the bucket's advisory lock, which Merge takes too, so the sum of the grants never exceeds the capacity
// that was free when the lock was held. Bound: no overshoot from the store; the instance may still admit up to its granted slice locally. A
// grant is not replayed (no Batch): a lost acknowledgement leaves the slice charged until it leaks, which fails closed.
type Reserver interface {
	Reserve(ctx context.Context, rs []Reservation) ([]Reserved, error)
}

// Reservation asks for up to Want of a bucket of Capacity.
type Reservation struct {
	Key            BucketKey
	Want, Capacity float64
}

// Reserved is what was granted (0 when the bucket is full) and the level after it.
type Reserved struct {
	Key     BucketKey
	Granted float64
	Level   float64
	At      time.Time
}

func (s *PgStore) Reserve(ctx context.Context, rs []Reservation) ([]Reserved, error) {
	out := make([]Reserved, len(rs))
	ord := make([]int, len(rs))
	locks := make([]int64, len(rs))
	for i, r := range rs {
		if err := (Delta{Key: r.Key, Capacity: r.Capacity}).valid(); err != nil {
			return nil, err
		}
		if !(r.Want >= 0 && r.Want <= maxAmount) || math.IsNaN(r.Want) {
			return nil, invalid("reservation of %v", r.Want)
		}
		ord[i], locks[i] = i, r.Key.lockID()
	}
	sort.SliceStable(ord, func(a, b int) bool { return locks[ord[a]] < locks[ord[b]] })
	err := s.system(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := lockAndClaim(ctx, tx, locks, nil); err != nil {
			return err
		}
		for _, i := range ord {
			r := rs[i]
			// A merge of cost 0 first: it leaks the bucket at the rate of THIS capacity and stores that capacity, so the room below is the room the
			// grant is merged into (the read definer leaks at the stored, possibly older, rate).
			cur, err := queryAll(ctx, tx, []pgStmt{{kMerge, mergeArgs(Delta{Key: r.Key, Capacity: r.Capacity})}})
			if err != nil {
				return err
			}
			grant, m := math.Max(0, math.Min(r.Want, r.Capacity-cur[0].level)), cur
			if grant > 0 {
				if m, err = queryAll(ctx, tx, []pgStmt{{kMerge, mergeArgs(Delta{Key: r.Key, Cost: grant, Capacity: r.Capacity})}}); err != nil {
					return err
				}
			}
			out[i] = Reserved{Key: r.Key, Granted: grant, Level: m[0].level, At: m[0].at}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

package customers

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (f *fakeFX) RebaseBatch(_ context.Context, q db.Querier, _ uuid.UUID, version string, limit int) ([]RebaseRow, error) {
	var out []RebaseRow
	for _, c := range f.live() {
		if (c.Ver == nil || *c.Ver != version) && !f.Locked[c.ID] {
			out = append(out, RebaseRow{ID: c.ID, ARRCents: *c.ARR, Currency: c.Cur})
		}
	}
	slices.SortFunc(out, func(a, b RebaseRow) int { return slices.Compare(a.ID[:], b.ID[:]) })
	if len(out) > limit {
		out = out[:limit]
	}
	f.Batches = append(f.Batches, len(out))
	if len(out) == 0 {
		f.EmptyAt = append(f.EmptyAt, q)
	} else {
		f.BatchAt = append(f.BatchAt, q)
	}
	return out, nil
}

func (f *fakeFX) RebaseApply(_ context.Context, _ db.Querier, _ uuid.UUID, version string, ids []uuid.UUID, bases []*int64) error {
	f.applies++
	if f.FailAfter != 0 && f.applies == f.FailAfter {
		return context.DeadlineExceeded
	}
	for i, id := range ids {
		for _, c := range f.Custs {
			if c.ID == id {
				v := version
				c.Base, c.Ver, c.Touched = bases[i], &v, c.Touched+1
			}
		}
	}
	if f.afterApply != nil {
		f.afterApply()
	}
	return nil
}

func (f *fakeFX) HealthEnabled(context.Context, db.Querier, uuid.UUID) (bool, error) {
	return f.Health, nil
}

func (f *fakeFX) CustomerLive(_ context.Context, _ db.Querier, _ uuid.UUID, id uuid.UUID) (bool, error) {
	f.CustomerChecks++
	for _, c := range f.Custs {
		if c.ID == id {
			return !c.Deleted, nil
		}
	}
	return false, nil
}

func (f *fakeFX) Locks() int { return len(f.Shared) }

func i64(v int64) *int64 { return &v }

func (f *fakeFX) RebasePending(_ context.Context, _ db.Querier, _ uuid.UUID, version string) (int, error) {
	n := 0
	for _, c := range f.live() {
		if c.Ver == nil || *c.Ver != version {
			n++
		}
	}
	return n, nil
}

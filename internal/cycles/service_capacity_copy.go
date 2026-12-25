package cycles

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrSystemOnly: copy forward is run by the scheduler as the system actor, never for a user.
var ErrSystemOnly = errors.New("cycles: copy forward is a system operation")

// CopyForward is RULE-16: it copies the capacity rows of the previous cycle of the team into the new cycle, for the members that are still active
// members of the team (auto_copied, no set_by_id, no time off, no note) and refreshes capacity_total. It is idempotent (a member that has a row is left
// alone, so a second run inserts nothing) and bounded (MaxCopyRows, Truncated says more existed). Rows of a previous cycle in another unit are not copied: the
// numbers would mean something else. It locks the new cycle, serialising with PutCapacity, and stages no event (cycle.created covers the new cycle).
func (s *Cycles) CopyForward(ctx context.Context, tx db.Tx, id uuid.UUID) (CopyResult, error) {
	a, err := actorOf(ctx)
	if err != nil {
		return CopyResult{}, err
	}
	if !s.capacityWired() {
		return CopyResult{}, ErrNoCapacity
	}
	if !a.IsSystem() {
		return CopyResult{}, ErrSystemOnly
	}
	cur, err := s.store.Lock(ctx, tx, a.WorkspaceID, id)
	if err != nil {
		return CopyResult{}, err
	}
	prev, ok, err := s.capStore.Previous(ctx, tx, a.WorkspaceID, cur.TeamID, cur.Number)
	if err != nil || !ok {
		return CopyResult{}, err
	}
	p, err := s.store.Get(ctx, tx, a.WorkspaceID, prev)
	if err != nil || p.CapacityUnit != cur.CapacityUnit {
		return CopyResult{}, err
	}
	src, err := s.capStore.Source(ctx, tx, a.WorkspaceID, prev, cur.TeamID, MaxCopyRows+1)
	if err != nil {
		return CopyResult{}, err
	}
	out := CopyResult{Truncated: len(src) > MaxCopyRows}
	if out.Truncated {
		src = src[:MaxCopyRows]
	}
	for i := range src {
		src[i].ID = newID()
	}
	if len(src) == 0 {
		return out, nil
	}
	if out.Copied, err = s.capStore.InsertCopied(ctx, tx, a.WorkspaceID, id, cur.CapacityUnit, src); err != nil {
		return CopyResult{}, err
	}
	return out, s.capStore.RefreshTotal(ctx, tx, a.WorkspaceID, id)
}

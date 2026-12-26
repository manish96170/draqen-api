package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// writeCapacity writes the changed rows in one statement, refreshes capacity_total, reads the status the response shows and stages the events last.
func (s *Cycles) writeCapacity(ctx context.Context, tx db.Tx, a reqctx.Actor, r capacityPut, rows []CapacityInput) (CapacityResult, error) {
	changed := changedRows(rows, r.old)
	if len(changed) > 0 {
		var setBy *uuid.UUID
		if a.UserID != uuid.Nil {
			setBy = &a.UserID
		}
		ids, err := s.capStore.Upsert(ctx, tx, a.WorkspaceID, r.cur.ID, r.cur.CapacityUnit, setBy, newRows(changed))
		if err != nil {
			return CapacityResult{}, err
		}
		if err := s.capStore.RefreshTotal(ctx, tx, a.WorkspaceID, r.cur.ID); err != nil {
			return CapacityResult{}, err
		}
		list, err := s.capacityList(ctx, tx, a, r.cur)
		if err != nil {
			return CapacityResult{}, err
		}
		return CapacityResult{List: list, Changed: len(changed)}, s.stage(ctx, tx, evCapacity(r.cur, changed, r.old, ids))
	}
	list, err := s.capacityList(ctx, tx, a, r.cur)
	return CapacityResult{List: list}, err
}

func newRows(in []CapacityInput) []CapacityRow {
	out := make([]CapacityRow, len(in))
	for i, r := range in {
		out[i] = CapacityRow{ID: newID(), UserID: r.UserID, Capacity: r.Capacity, Availability: *r.Availability, TimeOffDays: r.TimeOffDays, Note: r.Note}
	}
	return out
}

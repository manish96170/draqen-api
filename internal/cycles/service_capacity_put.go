package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// capacityAttrs is the resource the own_only condition of cycle.capacity.edit is decided on (RULE-18): when every row is the caller's it is the caller's
// own, otherwise it names a member that is not the caller, so the condition is decided (never unknown) and a holder of the atom under own_only is denied.
func capacityAttrs(actor uuid.UUID, rows []CapacityInput) authz.Attrs {
	for _, r := range rows {
		if r.UserID != actor {
			return authz.Attrs{CreatorID: r.UserID, AssigneeIDs: []uuid.UUID{r.UserID}}
		}
	}
	return authz.Attrs{CreatorID: actor, AssigneeIDs: []uuid.UUID{actor}}
}

type capacityPut struct {
	cur      Cycle
	verr     error
	perr     error
	on       bool
	eligible map[uuid.UUID]bool
	old      map[uuid.UUID]CapacityRow
	count    int
}

func (s *Cycles) gatherCapacity(ctx context.Context, tx db.Tx, a reqctx.Actor, id uuid.UUID, rows []CapacityInput) (capacityPut, error) {
	var r capacityPut
	var err error
	if r.cur, err = s.store.Lock(ctx, tx, a.WorkspaceID, id); err != nil {
		return r, err
	}
	r.verr = s.visible(ctx, tx, a, r.cur.TeamID)
	if r.on, r.perr = s.capSet.Enabled(ctx, tx, a.WorkspaceID, r.cur.TeamID); r.perr != nil {
		return r, nil
	}
	ids := userIDs(rows)
	if r.eligible, err = s.capStore.Eligible(ctx, tx, a.WorkspaceID, r.cur.TeamID, ids); err != nil {
		return r, err
	}
	if r.old, err = s.capStore.Current(ctx, tx, a.WorkspaceID, id, ids); err != nil {
		return r, err
	}
	r.count, err = s.capStore.Count(ctx, tx, a.WorkspaceID, id)
	return r, err
}

// refuse is the order of the answers once the permission is known: a hidden team is 404 before a denial is 403 (no existence leak), then the setting,
// then the rows. An own_only holder who sends a foreign row is denied by the atom itself, before any member is looked up.
func (r capacityPut) refuse(authErr error, rows []CapacityInput) error {
	switch {
	case r.verr != nil:
		return r.verr
	case authErr != nil:
		return authErr
	case r.perr != nil:
		return r.perr
	case !r.on:
		return ErrCapacityDisabled
	}
	added := 0
	for i, in := range rows {
		if !r.eligible[in.UserID] {
			return rowErr(i, "user_id", "unknown_reference", "The member does not exist or is not a member of the team.")
		}
		if _, ok := r.old[in.UserID]; !ok {
			added++
		}
	}
	if r.count+added > MaxCapacityRows {
		return &FieldError{Path: "rows", Code: "too_many", Message: "A cycle holds capacity for at most 200 members."}
	}
	return nil
}

// PutCapacity upserts capacity rows (RULE-17, RULE-18) all or nothing: the input is validated first, the cycle row is locked, every domain read is done,
// the one permission check (cycle.capacity.edit, own_only decided on the rows) runs, and only then are rows written, the counter refreshed, the status
// read and the capacity.updated events staged (one per changed row). set_by_id is the caller. Rows equal to the stored ones are not written.
func (s *Cycles) PutCapacity(ctx context.Context, tx db.Tx, id uuid.UUID, in []CapacityInput) (CapacityResult, error) {
	a, err := actorOf(ctx)
	if err != nil {
		return CapacityResult{}, err
	}
	if !s.capacityWired() {
		return CapacityResult{}, ErrNoCapacity
	}
	rows, err := checkCapacityRows(in)
	if err != nil {
		return CapacityResult{}, err
	}
	r, err := s.gatherCapacity(ctx, tx, a, id, rows)
	if err != nil {
		return CapacityResult{}, err
	}
	authErr := s.gate.Require(ctx, a, atomCapacityEdit, authz.Scope{TeamID: r.cur.TeamID, Attrs: capacityAttrs(a.UserID, rows)}, false)
	if err := r.refuse(authErr, rows); err != nil {
		return CapacityResult{}, err
	}
	return s.writeCapacity(ctx, tx, a, r, rows)
}

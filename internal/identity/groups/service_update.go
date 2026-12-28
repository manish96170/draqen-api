package groups

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity/authzinv"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Update renames or re-describes a live group under its row lock (expected_version, RULE-64) and stages group.updated. It needs group.manage. A patch
// that changes nothing writes nothing and stages nothing. The member type and the source never change here.
func (s *Service) Update(ctx context.Context, tx db.Tx, id uuid.UUID, in UpdateInput) (Group, error) {
	a, err := s.begin(ctx, tx)
	if err != nil {
		return Group{}, err
	}
	cur, err := s.store.Get(ctx, tx, a.WorkspaceID, id, LockUpdate)
	if err != nil {
		return Group{}, err
	}
	if cur.ArchivedAt != nil {
		return Group{}, ErrArchived
	}
	if cur.Source != SourceManual {
		return Group{}, ErrSourceReadonly
	}
	if cur.Version != in.ExpectedVersion {
		return Group{}, &ConflictError{Current: cur}
	}
	name, desc, err := merge(cur, in)
	if err != nil {
		return Group{}, err
	}
	if name == cur.Name && samePtr(desc, cur.Description) {
		return cur, nil
	}
	if ok, err := s.store.Update(ctx, tx, a.WorkspaceID, cur.ID, cur.Version, name, desc); err != nil || !ok {
		return Group{}, orConflict(err)
	}
	out, err := s.store.Get(ctx, tx, a.WorkspaceID, cur.ID, LockNone)
	if err != nil {
		return Group{}, err
	}
	if err := s.events.Emit(ctx, tx, evUpdated(cur, out)); err != nil {
		return Group{}, err
	}
	return out, s.inv.Mark(ctx, tx, authzinv.Mark{Reason: "group.updated", Scopes: []authzinv.Scope{authzinv.ScopeWorkspace}})
}

func merge(cur Group, in UpdateInput) (string, *string, error) {
	name, desc := cur.Name, cur.Description
	var err error
	if in.Name != nil {
		if name, err = cleanName(*in.Name); err != nil {
			return "", nil, err
		}
	}
	if in.Description != nil {
		if desc, err = cleanDesc(in.Description); err != nil {
			return "", nil, err
		}
	}
	return name, desc, nil
}

func orConflict(err error) error {
	if err != nil {
		return err
	}
	return ErrVersionConflict
}

package groups

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity/authzinv"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

// Create inserts a manual group, adds its first members and stages group.created (and one group.member_added per user). It needs group.manage. The
// member type is fixed here and never changes; customer_id is for customer groups only.
func (s *Service) Create(ctx context.Context, tx db.Tx, in CreateInput) (Group, error) {
	a, err := s.begin(ctx, tx)
	if err != nil {
		return Group{}, err
	}
	g, err := prepare(a.WorkspaceID, in)
	if err != nil {
		return Group{}, err
	}
	if err := s.store.Insert(ctx, tx, g); err != nil {
		return Group{}, err
	}
	added, err := s.join(ctx, tx, g, in.UserIDs)
	if err != nil {
		return Group{}, err
	}
	out, err := s.store.Get(ctx, tx, g.WorkspaceID, g.ID, LockNone)
	if err != nil {
		return Group{}, err
	}
	if err := s.events.Emit(ctx, tx, evCreated(out)); err != nil {
		return Group{}, err
	}
	if err := s.stageAdded(ctx, tx, out, added); err != nil {
		return Group{}, err
	}
	return out, s.inv.Mark(ctx, tx, authzinv.Mark{Reason: "group.created", Scopes: []authzinv.Scope{authzinv.ScopeWorkspace}, Users: added})
}

func prepare(ws uuid.UUID, in CreateInput) (Group, error) {
	name, err := cleanName(in.Name)
	if err != nil {
		return Group{}, err
	}
	desc, err := cleanDesc(in.Description)
	if err != nil {
		return Group{}, err
	}
	typ, err := cleanType(in.MemberType)
	if err != nil {
		return Group{}, err
	}
	if in.CustomerID != nil && (typ != MemberCustomer || *in.CustomerID == uuid.Nil) {
		return Group{}, bad("customer_id", "invalid")
	}
	if len(in.UserIDs) > MaxBatch {
		return Group{}, bad("user_ids", "too_many")
	}
	return Group{ID: ids.New(), WorkspaceID: ws, Name: name, Description: desc, MemberType: typ, Source: SourceManual, CustomerID: in.CustomerID, Version: 1}, nil
}

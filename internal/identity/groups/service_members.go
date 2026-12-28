package groups

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity/authzinv"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// AddMembers adds users to a manual group (idempotent: users already in it are skipped) and stages one group.member_added per new user. It needs
// group.manage, at most MaxBatch ids. Every user must be a member of the workspace with the member type of the group (RULE-16), else nothing is added.
func (s *Service) AddMembers(ctx context.Context, tx db.Tx, group uuid.UUID, users []uuid.UUID) (Group, error) {
	g, err := s.lockedManual(ctx, tx, group)
	if err != nil {
		return Group{}, err
	}
	if err := s.checkGrants(ctx, tx, g, users); err != nil {
		return Group{}, err
	}
	added, err := s.join(ctx, tx, g, users)
	if err != nil {
		return Group{}, err
	}
	out, err := s.store.Get(ctx, tx, g.WorkspaceID, g.ID, LockNone)
	if err != nil || len(added) == 0 {
		return out, err
	}
	if err := s.stageAdded(ctx, tx, g, added); err != nil {
		return Group{}, err
	}
	m := authzinv.Mark{Reason: "group.member_added", Scopes: []authzinv.Scope{authzinv.ScopeUser}, Users: added}
	return out, s.inv.Mark(ctx, tx, m)
}

// RemoveMember removes one user from a manual group and stages group.member_removed; ErrNotAMember when the user is not in it. It needs group.manage.
func (s *Service) RemoveMember(ctx context.Context, tx db.Tx, group, user uuid.UUID) (Group, error) {
	g, err := s.lockedManual(ctx, tx, group)
	if err != nil {
		return Group{}, err
	}
	ok, err := s.store.RemoveMember(ctx, tx, g.WorkspaceID, g.ID, user)
	if err != nil {
		return Group{}, err
	}
	if !ok {
		return Group{}, ErrNotAMember
	}
	out, err := s.store.Get(ctx, tx, g.WorkspaceID, g.ID, LockNone)
	if err != nil {
		return Group{}, err
	}
	if err := s.events.Emit(ctx, tx, evMember("group.member_removed", g, user)); err != nil {
		return Group{}, err
	}
	m := authzinv.Mark{Reason: "group.member_removed", Scopes: []authzinv.Scope{authzinv.ScopeUser}, Users: []uuid.UUID{user}}
	return out, s.inv.Mark(ctx, tx, m)
}

// checkGrants applies the escalation check (RULE-14) when the group holds live role assignments: the actor must be able to grant every one of them, also
// to itself. A group without assignments grants nothing, so joining it needs only group.manage.
func (s *Service) checkGrants(ctx context.Context, tx db.Tx, g Group, users []uuid.UUID) error {
	a, ok := reqctx.ActorFrom(ctx)
	if !ok {
		return ErrNoActor
	}
	n, err := s.store.LiveAssignments(ctx, tx, g.WorkspaceID, g.ID)
	if err != nil || n == 0 {
		return err
	}
	return s.grants.CheckGroupGrants(ctx, tx, a, g.WorkspaceID, g.ID, users)
}

// lockedManual is the start of a member write: authorize, lock the group FOR SHARE (member writes run side by side, an archive or edit waits), refuse an
// archived group and a group whose membership comes from an identity provider.
func (s *Service) lockedManual(ctx context.Context, tx db.Tx, group uuid.UUID) (Group, error) {
	a, err := s.begin(ctx, tx)
	if err != nil {
		return Group{}, err
	}
	g, err := s.store.Get(ctx, tx, a.WorkspaceID, group, LockShare)
	if err != nil {
		return Group{}, err
	}
	switch {
	case g.ArchivedAt != nil:
		return Group{}, ErrArchived
	case g.Source != SourceManual:
		return Group{}, ErrSourceReadonly
	}
	return g, nil
}

// join validates and inserts users into a locked, live, manual group; it returns the ids that were new. It stages nothing: every table write of a
// transaction comes before its first event (lock order, domain rows before audit.write).
func (s *Service) join(ctx context.Context, tx db.Tx, g Group, users []uuid.UUID) ([]uuid.UUID, error) {
	users, err := distinct(users)
	if err != nil || len(users) == 0 {
		return nil, err
	}
	states, err := s.store.MemberStates(ctx, tx, g.WorkspaceID, users)
	if err != nil {
		return nil, err
	}
	if err := checkStates(g, users, states); err != nil {
		return nil, err
	}
	return s.store.AddMembers(ctx, tx, g.WorkspaceID, g.ID, g.MemberType, users)
}

func (s *Service) stageAdded(ctx context.Context, tx db.Tx, g Group, added []uuid.UUID) error {
	for _, u := range added {
		if err := s.events.Emit(ctx, tx, evMember("group.member_added", g, u)); err != nil {
			return err
		}
	}
	return nil
}

func distinct(in []uuid.UUID) ([]uuid.UUID, error) {
	if len(in) > MaxBatch {
		return nil, bad("user_ids", "too_many")
	}
	if slices.Contains(in, uuid.Nil) {
		return nil, bad("user_ids", "invalid")
	}
	out := slices.Clone(in)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return slices.Compact(out), nil
}

// checkStates: every user is known, not removed, of the group's member type and, for an organisation group, of the same organisation.
func checkStates(g Group, users []uuid.UUID, states []MemberState) error {
	if len(states) != len(users) {
		return ErrMemberNotFound
	}
	for _, st := range states {
		switch {
		case st.Status == "removed":
			return ErrMemberNotFound
		case st.MemberType != g.MemberType:
			return ErrMemberTypeMismatch
		case g.OrganizationID != nil && (st.OrganizationID == nil || *st.OrganizationID != *g.OrganizationID):
			return ErrOrganizationMismatch
		}
	}
	return nil
}

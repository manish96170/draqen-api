package groups

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity/authzinv"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Archive archives a group (RULE-16): in one transaction the role assignments the group holds are revoked, every membership is removed and archived_at
// is set; it stages group.deleted, one role_assignment.revoked per assignment and one group.member_removed per user. It needs group.manage. Archiving
// an archived group changes nothing and answers the group as stored. There is no restore: the spec has none (open point).
func (s *Service) Archive(ctx context.Context, tx db.Tx, id uuid.UUID) (Group, error) {
	a, err := s.begin(ctx, tx)
	if err != nil {
		return Group{}, err
	}
	cur, err := s.store.Get(ctx, tx, a.WorkspaceID, id, LockUpdate)
	if err != nil || cur.ArchivedAt != nil {
		return cur, err
	}
	if cur.Source != SourceManual {
		return Group{}, ErrSourceReadonly
	}
	var by *uuid.UUID
	if a.UserID != uuid.Nil {
		by = &a.UserID
	}
	revoked, err := s.store.RevokeAssignments(ctx, tx, a.WorkspaceID, cur.ID, by)
	if err != nil {
		return Group{}, err
	}
	users, err := s.store.DeleteMembers(ctx, tx, a.WorkspaceID, cur.ID)
	if err != nil {
		return Group{}, err
	}
	if ok, err := s.store.Archive(ctx, tx, a.WorkspaceID, cur.ID); err != nil || !ok {
		return Group{}, orConflict(err)
	}
	out, err := s.store.Get(ctx, tx, a.WorkspaceID, cur.ID, LockNone)
	if err != nil {
		return Group{}, err
	}
	if err := s.stageArchive(ctx, tx, out, revoked, users); err != nil {
		return Group{}, err
	}
	return out, s.inv.Mark(ctx, tx, authzinv.Mark{Reason: "group.archived", Scopes: []authzinv.Scope{authzinv.ScopeWorkspace}, Users: users})
}

func (s *Service) stageArchive(ctx context.Context, tx db.Tx, g Group, revoked, users []uuid.UUID) error {
	if err := s.events.Emit(ctx, tx, evDeleted(g)); err != nil {
		return err
	}
	for _, r := range revoked {
		if err := s.events.Emit(ctx, tx, evRevoked(g, r)); err != nil {
			return err
		}
	}
	for _, u := range users {
		if err := s.events.Emit(ctx, tx, evMember("group.member_removed", g, u)); err != nil {
			return err
		}
	}
	return nil
}

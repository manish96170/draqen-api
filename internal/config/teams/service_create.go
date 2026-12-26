package teams

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Create inserts a team and its closure rows and stages team.created. It needs team.create; a parent the actor cannot see is answered like a missing one.
// The plan caps (teams.max, private_teams, sub_teams.max_depth) are checked by the caller; the database enforces the hard depth cap and the tree rules.
func (s *Service) Create(ctx context.Context, tx db.Tx, in CreateInput) (Team, error) {
	a, err := tenant(ctx, tx, true)
	if err != nil {
		return Team{}, err
	}
	if err := s.gate.Require(ctx, a, atomTeamCreate, authz.Scope{}, false); err != nil {
		return Team{}, err
	}
	t, err := s.prepare(ctx, tx, a.WorkspaceID, in)
	if err != nil {
		return Team{}, err
	}
	if t.ParentTeamID != nil {
		if err := s.checkParent(ctx, tx, a, *t.ParentTeamID); err != nil {
			return Team{}, err
		}
	}
	if a.UserID != uuid.Nil {
		t.CreatedByID = &a.UserID
	}
	if err := s.store.Insert(ctx, tx, t); err != nil {
		return Team{}, err
	}
	if err := s.store.InsertClosure(ctx, tx, t.WorkspaceID, t.ID, t.ParentTeamID); err != nil {
		return Team{}, err
	}
	out, err := s.store.Get(ctx, tx, t.WorkspaceID, t.ID, LockNone)
	if err != nil {
		return Team{}, err
	}
	return out, s.events.Emit(ctx, tx, evCreated(out))
}

func (s *Service) prepare(ctx context.Context, q db.Querier, ws uuid.UUID, in CreateInput) (Team, error) {
	key, err := NormalizeKey(in.Key)
	if err != nil {
		return Team{}, err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return Team{}, err
	}
	d, i, c, err := cleanMeta(in.Description, in.Icon, in.Color)
	if err != nil {
		return Team{}, err
	}
	known, err := s.store.KeyKnown(ctx, q, ws, key)
	if err != nil {
		return Team{}, err
	}
	if known {
		return Team{}, ErrKeyTaken
	}
	sk, err := s.store.NextSortKey(ctx, q, ws, in.ParentTeamID)
	if err != nil {
		return Team{}, err
	}
	return Team{ID: ids.New(), WorkspaceID: ws, Key: key, Name: name, Description: d, Icon: i, Color: c, SortKey: sk, IsPrivate: in.IsPrivate,
		ParentTeamID: in.ParentTeamID, OrganizationID: in.OrganizationID}, nil
}

// checkParent locks the parent against a concurrent delete and hides it from an actor who may not see it.
func (s *Service) checkParent(ctx context.Context, q db.Querier, a reqctx.Actor, parent uuid.UUID) error {
	p, err := s.store.Get(ctx, q, a.WorkspaceID, parent, LockShare)
	if err == nil {
		var ok bool
		if ok, err = s.visible(ctx, q, a, p); err == nil && !ok {
			err = ErrNotFound
		}
	}
	if errors.Is(err, ErrNotFound) {
		return ErrParentNotFound
	}
	return err
}

package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// AtomReadInternal lets an internal member read internal categories.
const AtomReadInternal = "kb.read.internal"

// List is listKbCategories: the flat tree the actor may read, sorted by sort_key. The Viewer is derived from the authenticated actor
// (member type, customer, tier, kb.read.internal), never supplied by the caller, and visibility.Category decides what is readable. The
// contract does not paginate it (create enforces at most MaxCategoriesPerLanguage per language, so the read never truncates), so there is no cursor.
func (s *Service) List(ctx context.Context, actor reqctx.Actor, q ListQuery) (out []kb.Category, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return nil, err
	}
	if q.Audience != "" && !q.Audience.Valid() {
		return nil, fieldErr("audience", "invalid", "Unknown audience.")
	}
	ctx = reqctx.WithActor(ctx, actor)
	err = s.db.Read(ctx, func(ctx context.Context, tx db.Querier) error {
		if err := s.authz.Require(ctx, actor, AtomRead, authz.Scope{}, false); err != nil {
			return err
		}
		v, err := s.viewer(ctx, tx, actor, q)
		if err != nil {
			return err
		}
		out, err = s.store.List(ctx, tx, ws, v, q)
		return err
	})
	return out, err
}

func (s *Service) viewer(ctx context.Context, tx db.Querier, actor reqctx.Actor, q ListQuery) (visibility.Viewer, error) {
	d, err := s.authz.Can(ctx, actor, AtomReadInternal, authz.Scope{})
	if err != nil {
		return visibility.Viewer{}, err
	}
	var tier *uuid.UUID
	if actor.CustomerID != uuid.Nil {
		if tier, err = s.store.Tier(ctx, tx, actor.WorkspaceID, actor.CustomerID); err != nil {
			return visibility.Viewer{}, err
		}
	}
	def, err := s.store.DefaultLanguage(ctx, tx, actor.WorkspaceID)
	if err != nil {
		return visibility.Viewer{}, err
	}
	return visibility.FromActor(actor, tier, d.Allow, visibility.ReaderLanguages(q.Language, "", def)), nil
}

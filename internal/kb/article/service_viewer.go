// kb:authoring

package article

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// viewer is the reader of one request: the Viewer of the audience predicate and whether the actor is an internal author who may see drafts
// (kb.author, kb.review or kb.publish, plus kb.read.internal, which kb.author implies, F13 6).
type viewer struct {
	v      visibility.Viewer
	author bool
}

// viewerOf derives the Viewer from the authenticated actor, never from the caller: member type, customer, tier (loaded from the
// customer row) and the result of authz for kb.read.internal. The languages are RULE-27's preference list.
func (s *Service) viewerOf(ctx context.Context, tx db.Querier, actor reqctx.Actor, explicit string) (viewer, error) {
	d, err := s.authz.Can(ctx, actor, AtomReadInternal, authz.Scope{})
	if err != nil {
		return viewer{}, err
	}
	var tier *uuid.UUID
	if actor.CustomerID != uuid.Nil {
		if tier, err = s.store.Tier(ctx, tx, actor.WorkspaceID, actor.CustomerID); err != nil {
			return viewer{}, err
		}
	}
	def, err := s.store.DefaultLanguage(ctx, tx, actor.WorkspaceID)
	if err != nil {
		return viewer{}, err
	}
	v := visibility.FromActor(actor, tier, d.Allow, visibility.ReaderLanguages(explicit, actor.Language, def))
	if !v.CanSeeInternal() {
		return viewer{v: v}, nil
	}
	ok, err := s.holds(ctx, actor, authz.Scope{}, AtomAuthor, AtomReview, AtomPublish)
	return viewer{v: v, author: ok}, err
}

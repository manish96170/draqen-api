// kb:authoring

package article

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// versionsRead is the frame of the three version reads, in the order of the draft view of getKbArticle: (1) the actor holds kb.author or
// kb.review at all, else 403; (2) the article is live in the workspace, else 404 (missing, other workspace by RLS, soft-deleted); (3) the
// actor may see the draft of THIS article (canDraft: kb.author own_only, or kb.review), else the same 404, so an author cannot probe the ids
// of other people's articles. Versions are authoring data: no audience predicate, no customer and no public reader reaches them. getKbArticle
// does no plan check in the service (the 402 of the contract is the router's), and neither do these reads. No lock is taken.
func (s *Service) versionsRead(ctx context.Context, actor reqctx.Actor, id uuid.UUID, fn func(ctx context.Context, tx db.Querier, ws uuid.UUID) error) error {
	ws, err := wsOf(actor)
	if err != nil {
		return err
	}
	ctx = reqctx.WithActor(ctx, actor)
	return s.db.Read(ctx, func(ctx context.Context, tx db.Querier) error {
		if ok, err := s.canDraft(ctx, actor, selfScope(actor)); err != nil || !ok {
			if err == nil {
				err = forbidden()
			}
			return err
		}
		a, err := s.store.LiveArticle(ctx, tx, ws, id)
		if err != nil {
			return err
		}
		if ok, err := s.canDraft(ctx, actor, scopeOf(actor, a)); err != nil || !ok {
			return kb.NotFound("article")
		}
		return fn(ctx, tx, ws)
	})
}

// GetVersion is getKbVersion: one version of the article with its body.
func (s *Service) GetVersion(ctx context.Context, actor reqctx.Actor, q VersionQuery) (out Version, err error) {
	if q.VersionNo < 1 {
		return out, fieldErr("version_no", "invalid", "Must be at least 1.")
	}
	err = s.versionsRead(ctx, actor, q.ID, func(ctx context.Context, tx db.Querier, ws uuid.UUID) (err error) {
		out, err = s.store.GetVersion(ctx, tx, ws, q.ID, q.VersionNo)
		return err
	})
	return out, err
}

// kb:authoring

package article

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// conflict is the 409 of a stale expected_version. It carries the current article only when the actor may read it (RULE-11): an author or
// reviewer of this article gets the authoring view, a reader the projection of what they may see; an actor who fails the SAME canGet check as
// getKbArticle (a kb.delete-only holder) gets a plain conflict, so the 409 never discloses an article the actor could not get.
func (s *Service) conflict(ctx context.Context, tx db.Tx, actor reqctx.Actor, a Article) error {
	if ok, err := s.canGet(ctx, actor, scopeOf(actor, a)); err != nil {
		return err
	} else if !ok {
		return kb.VersionConflict(nil)
	}
	w, err := s.viewerOf(ctx, tx, actor, "")
	if err != nil {
		return err
	}
	if ok, err := s.canDraft(ctx, actor, scopeOf(actor, a)); err != nil {
		return err
	} else if ok && w.v.CanSeeInternal() {
		return kb.VersionConflict(a)
	}
	seen, err := s.store.Get(ctx, tx, a.WorkspaceID, w.v, false, a.ID)
	if err != nil {
		return kb.VersionConflict(nil)
	}
	return kb.VersionConflict(Project(w.v, seen))
}

// restoreConflict names the unique index a restore violated: the slug of the language (slug_taken) or the language of the translation group
// (translation_exists); anything else is returned as it is.
func restoreConflict(err error, slug string) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23505" {
		return err
	}
	if pg.ConstraintName == "ux_kb_articles_translation" {
		return TranslationExists()
	}
	return kb.SlugTaken(slug)
}

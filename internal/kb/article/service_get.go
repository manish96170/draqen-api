package article

import (
	"context"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Get is getKbArticle. The default view is the published content under the audience predicate (visibility.Apply in the store) with the
// Viewer derived from the actor; a hidden article is the same 404 as a missing one. view=draft is for internal authors only: for anyone
// else it is 404 (F13 6). Language resolves the sibling translation with fallback (RULE-27); translations lists only published, visible siblings.
func (s *Service) Get(ctx context.Context, actor reqctx.Actor, q GetQuery) (out Article, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if q.View != "" && q.View != "published" && q.View != "draft" {
		return out, fieldErr("view", "invalid", "Unknown view.")
	}
	ctx = reqctx.WithActor(ctx, actor)
	err = s.db.Read(ctx, func(ctx context.Context, tx db.Querier) error {
		if ok, err := s.canGet(ctx, actor, selfScope(actor)); err != nil || !ok {
			if err == nil {
				err = forbidden()
			}
			return err
		}
		w, err := s.viewerOf(ctx, tx, actor, q.Language)
		if err != nil {
			return err
		}
		draft := q.View == "draft"
		if draft && !w.author {
			return kb.NotFound("article")
		}
		if out, err = s.store.Get(ctx, tx, ws, w.v, draft, q.ID); err != nil {
			return err
		}
		if draft {
			if ok, err := s.canDraft(ctx, actor, scopeOf(actor, out)); err != nil || !ok {
				return kb.NotFound("article")
			}
		}
		if err = s.resolve(ctx, tx, w, &out, draft); err != nil {
			return err
		}
		if !draft {
			out = Project(w.v, out)
		}
		return nil
	})
	return out, err
}

// resolve fills the translations (published, visible siblings only) and applies RULE-27: the article served is the sibling in the FIRST language
// of the viewer's ordered preferences [explicit language, user language, workspace default] that has a published, visible version; when none
// of them has one, the requested article itself. The draft view is never resolved to another language.
func (s *Service) resolve(ctx context.Context, tx db.Querier, w viewer, a *Article, draft bool) error {
	sibs, err := s.store.Siblings(ctx, tx, a.WorkspaceID, w.v, a.TranslationGroupID)
	if err != nil {
		return err
	}
	a.Translations = sibs
	if draft {
		return nil
	}
	for _, lang := range w.v.Languages {
		if lang == a.Language {
			return nil
		}
		for _, sib := range sibs {
			if sib.Language != lang {
				continue
			}
			sub, err := s.store.Get(ctx, tx, a.WorkspaceID, w.v, false, sib.ArticleID)
			if err != nil {
				return err
			}
			sub.Translations, sub.ResolvedLanguage = sibs, sub.Language
			*a = sub
			return nil
		}
	}
	return nil
}

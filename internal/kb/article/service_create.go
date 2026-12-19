// kb:authoring

package article

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Create is createKbArticle (RULE-1): audience defaults to internal, language to the workspace default, a translation group row and a
// draft version row are written in the same transaction, the slug comes from the title (-2, -3 on a collision, RULE-14 against child
// categories) and an explicit slug that is taken is 409 slug_taken. The category chain is share-locked root to leaf before anything else
// of the article is written (hand-off of KB-05).
func (s *Service) Create(ctx context.Context, actor reqctx.Actor, in CreateInput) (out Article, err error) {
	in, err = ValidateCreate(in)
	if err != nil {
		return out, err
	}
	body, err := NormalizeBody(in.Body)
	if err != nil {
		return out, err
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) (err error) {
		if err = s.authz.Require(ctx, actor, AtomAuthor, authz.Scope{}, false); err != nil {
			return err
		}
		out, err = s.create(ctx, tx, actor, ws, in, body)
		return err
	})
	return out, err
}

func (s *Service) create(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, in CreateInput, body Body) (Article, error) {
	lang := in.Language
	if lang == "" {
		l, err := s.store.DefaultLanguage(ctx, tx, ws)
		if err != nil {
			return Article{}, err
		}
		lang = l
	}
	if err := s.store.LockPaths(ctx, tx, ws, lang); err != nil {
		return Article{}, err
	}
	var chain []ChainNode
	if in.CategoryID != nil {
		if err := s.store.LockChain(ctx, tx, ws, *in.CategoryID); err != nil {
			return Article{}, err
		}
		c, err := s.store.Chain(ctx, tx, ws, *in.CategoryID)
		if err != nil {
			return Article{}, err
		}
		chain = c
	}
	if err := checkDraftPlacement(in.Audience, in.CategoryID != nil, chain); err != nil {
		return Article{}, err
	}
	group, err := s.group(ctx, tx, ws, lang, in.TranslationGroupID)
	if err != nil {
		return Article{}, err
	}
	a := Article{Article: kb.Article{ID: s.newID(), WorkspaceID: ws, CategoryID: in.CategoryID, TranslationGroupID: group, Language: lang,
		Audience: in.Audience, Status: kb.StatusDraft, Title: in.Title, Summary: in.Summary, Tags: in.Tags, Version: 1},
		OwnerID: in.OwnerID, CreatedByID: authorOf(actor), Body: body, ETag: etagOf(in.Title, in.Summary, body)}
	if len(chain) > 0 {
		a.CategoryPath = chain[len(chain)-1].Path
	}
	d := Draft{VersionID: s.newID(), ArticleID: a.ID, WorkspaceID: ws, State: "draft", Title: in.Title, Summary: in.Summary, Body: body,
		CategoryID: in.CategoryID, Audience: in.Audience, AuthorID: authorOf(actor)}
	a.DraftVersionID = &d.VersionID
	if err = s.insert(ctx, tx, actor, &a, d, in.Slug); err != nil {
		return a, err
	}
	out, err := s.store.GetForUpdate(ctx, tx, ws, a.ID)
	if err != nil {
		return out, err
	}
	return out, emitAll(ctx, tx, []pending{{typ: evCreated, a: out}})
}

// group returns the translation group of the new article: a fresh one, or the given group when it exists and has no live article of the
// language yet (a language exists once per group, RULE-28).
func (s *Service) group(ctx context.Context, tx db.Tx, ws uuid.UUID, lang string, given *uuid.UUID) (uuid.UUID, error) {
	if given == nil {
		id := s.newID()
		return id, s.store.InsertGroup(ctx, tx, ws, id, lang)
	}
	exists, taken, err := s.store.GroupState(ctx, tx, ws, *given, lang)
	switch {
	case err != nil:
		return uuid.Nil, err
	case !exists:
		return uuid.Nil, fieldErr("translation_group_id", "not_found", "Unknown translation group.")
	case taken:
		return uuid.Nil, TranslationExists()
	}
	return *given, nil
}

func authorOf(actor reqctx.Actor) *uuid.UUID {
	if actor.UserID == uuid.Nil {
		return nil
	}
	u := actor.UserID
	return &u
}

// insert plans the slug and writes the head and its draft; the retry covers a row that became visible between the plan and the insert.
func (s *Service) insert(ctx context.Context, tx db.Tx, actor reqctx.Actor, a *Article, d Draft, explicit string) error {
	base := explicit
	if base == "" {
		base = kb.Slugify(a.Title)
	}
	for try := 0; try <= MaxSlugRetries; try++ {
		slug, err := s.freeSlug(ctx, tx, a.WorkspaceID, a.Language, a.CategoryID, a.ID, base, explicit != "")
		if err != nil {
			return err
		}
		a.Slug, a.Path = slug, pathOf(a.CategoryPath, slug)
		ok, err := s.store.InsertHead(ctx, tx, *a, createdBy(actor))
		if err != nil {
			return slugTaken(err, slug)
		}
		if ok {
			if err = s.store.InsertVersion(ctx, tx, d); err != nil {
				return err
			}
			return s.store.DropRedirects(ctx, tx, a.WorkspaceID, a.Language, []string{a.Path})
		}
	}
	return kb.SlugTaken(base)
}

func createdBy(actor reqctx.Actor) string {
	switch actor.ActorType {
	case "app", "system", "rule":
		return string(actor.ActorType)
	}
	return "user"
}

func slugTaken(err error, slug string) error {
	if e := apperr.Wrap(err); e != nil && e.Code == apperr.CodeConflict {
		return kb.SlugTaken(slug)
	}
	return err
}

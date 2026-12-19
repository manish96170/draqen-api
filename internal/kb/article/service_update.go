// kb:authoring

package article

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Update is updateKbArticle (RULE-2, RULE-11): the draft autosave. expected_version is required; a stale one is 409 with the current article.
// Content (title, summary, body) goes to the working draft row in place and bumps kb_articles.version; it creates no version row and emits
// no event. A metadata change (category, audience, slug, tags, owner, review due) emits kb_article.updated with `changed`. On a published
// public article a slug or category change writes the redirect of the old path (RULE-13, live path wins, B83).
func (s *Service) Update(ctx context.Context, actor reqctx.Actor, in UpdateInput) (out Article, err error) {
	in, err = ValidateUpdate(in)
	if err != nil {
		return out, err
	}
	var body *Body
	if len(in.Body) > 0 {
		b, berr := NormalizeBody(in.Body)
		if berr != nil {
			return out, berr
		}
		body = &b
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) (err error) {
		out, err = s.update(ctx, tx, actor, ws, in, body)
		return err
	})
	return out, err
}

// lockSet takes the path lock of the language, then the category chains (the current category and the target one) share-locked root to
// leaf in one statement, then the article row: the order KB-05 expects. It returns errRetry when the category changed since the peek.
func (s *Service) lockSet(ctx context.Context, tx db.Tx, ws, id uuid.UUID, target ...uuid.UUID) (Article, error) {
	pk, err := s.store.PeekArticle(ctx, tx, ws, id)
	if err != nil {
		return Article{}, err
	}
	if err = s.store.LockPaths(ctx, tx, ws, pk.Language); err != nil {
		return Article{}, err
	}
	ids := target
	if pk.CategoryID != nil {
		ids = append([]uuid.UUID{*pk.CategoryID}, ids...)
	}
	if len(ids) > 0 {
		if err = s.store.LockChain(ctx, tx, ws, ids...); err != nil {
			return Article{}, err
		}
	}
	a, err := s.store.GetForUpdate(ctx, tx, ws, id)
	if err != nil {
		return a, err
	}
	if !sameID(a.CategoryID, pk.CategoryID) || a.Language != pk.Language {
		return a, errRetry
	}
	return a, nil
}

func sameID(a, b *uuid.UUID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func (s *Service) update(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, in UpdateInput, body *Body) (Article, error) {
	var target []uuid.UUID
	if in.Category.Set && in.Category.Val != nil {
		target = append(target, *in.Category.Val)
	}
	old, err := s.lockSet(ctx, tx, ws, in.ID, target...)
	if err != nil {
		return old, err
	}
	if old.DeletedAt != nil {
		return old, kb.NotFound("article")
	}
	if err = s.requireAny(ctx, actor, scopeOf(actor, old), AtomAuthor, AtomPublish); err != nil {
		return old, err
	}
	if in.ExpectedVersion != old.Version {
		return old, kb.VersionConflict(old)
	}
	if in.Audience != nil && *in.Audience != old.Audience && old.Status == kb.StatusPublished {
		if err = s.requireAny(ctx, actor, authz.Scope{}, AtomPublish); err != nil {
			return old, err
		}
	}
	return s.apply(ctx, tx, actor, old, in, body)
}

func (s *Service) apply(ctx context.Context, tx db.Tx, actor reqctx.Actor, old Article, in UpdateInput, body *Body) (Article, error) {
	next, changed := patchHead(old, in)
	content := contentOf(old, in, body)
	if len(changed) == 0 && content == nil {
		return old, nil
	}
	if content != nil && old.Status != kb.StatusPublished {
		next.Title, next.Summary, next.Body = content.title, content.summary, content.body
		next.ETag = etagOf(next.Title, next.Summary, next.Body)
	}
	before, after, err := s.placement(ctx, tx, old, &next, changed)
	if err != nil {
		return old, err
	}
	if err = s.reslug(ctx, tx, old, &next, in); err != nil {
		return old, err
	}
	if content != nil || hasAny(changed, "audience", "category_id") {
		if err = s.writeDraft(ctx, tx, actor, old, next, content); err != nil {
			return old, err
		}
	}
	if _, err = s.store.UpdateHead(ctx, tx, next); err != nil {
		return old, slugTaken(err, next.Slug)
	}
	if err = s.redirects(ctx, tx, old, next); err != nil {
		return old, err
	}
	out, err := s.store.GetForUpdate(ctx, tx, old.WorkspaceID, old.ID)
	if err != nil {
		return out, err
	}
	return out, emitAll(ctx, tx, updateEvents(old, out, changed, before, after))
}

func hasAny(have []string, want ...string) bool {
	for _, h := range have {
		for _, w := range want {
			if h == w {
				return true
			}
		}
	}
	return false
}

// placement loads the category chains before and after, and applies RULE-4 and RULE-5 to the new place. A published article may not exceed
// its chain (422); a draft only needs a live category (the publish gate is KB-07).
func (s *Service) placement(ctx context.Context, tx db.Tx, old Article, next *Article, changed []string) (before, after []ChainNode, err error) {
	if old.CategoryID != nil {
		if before, err = s.store.Chain(ctx, tx, old.WorkspaceID, *old.CategoryID); err != nil {
			return nil, nil, err
		}
	}
	after = before
	if hasAny(changed, "category_id") && next.CategoryID != nil {
		if after, err = s.store.Chain(ctx, tx, old.WorkspaceID, *next.CategoryID); err != nil {
			return nil, nil, err
		}
	} else if hasAny(changed, "category_id") {
		after = nil
	}
	if !hasAny(changed, "category_id", "audience") {
		return before, after, nil
	}
	if err = checkDraftPlacement(next.Audience, next.CategoryID != nil, after); err != nil {
		return nil, nil, err
	}
	if old.Status == kb.StatusPublished {
		err = checkPublishedPlacement(next.Audience, after)
	}
	if len(after) > 0 {
		next.CategoryPath = after[len(after)-1].Path
	} else {
		next.CategoryPath = ""
	}
	return before, after, err
}

// reslug applies a slug or category change: the slug must be free in the language and next to no child category of the new category (RULE-14).
func (s *Service) reslug(ctx context.Context, tx db.Tx, old Article, next *Article, in UpdateInput) error {
	moved := !sameID(old.CategoryID, next.CategoryID)
	if in.Slug == nil && !moved {
		return nil
	}
	slug, err := s.freeSlug(ctx, tx, old.WorkspaceID, old.Language, next.CategoryID, old.ID, next.Slug, true)
	if err != nil {
		return err
	}
	next.Slug, next.Path = slug, pathOf(next.CategoryPath, slug)
	return nil
}

// redirects is RULE-13: a slug or category change of a PUBLISHED PUBLIC article leaves a redirect from the old path; the new path is live, so
// a redirect from it is dropped (B83, a live path always wins).
func (s *Service) redirects(ctx context.Context, tx db.Tx, old, next Article) error {
	if next.Path == old.Path {
		return nil
	}
	if err := s.store.DropRedirects(ctx, tx, old.WorkspaceID, old.Language, []string{next.Path}); err != nil {
		return err
	}
	if old.Status != kb.StatusPublished || old.Audience != kb.AudiencePublic {
		return nil
	}
	return s.store.Redirect(ctx, tx, old.WorkspaceID, old.Language, old.Path, old.ID)
}

func (s *Service) writeDraft(ctx context.Context, tx db.Tx, actor reqctx.Actor, old, next Article, content *contentPatch) error {
	d := old.Draft
	fresh := d == nil
	if fresh {
		d = &Draft{VersionID: s.newID(), ArticleID: old.ID, WorkspaceID: old.WorkspaceID, State: "draft", Title: old.Title, Summary: old.Summary, Body: old.Body}
	}
	if content != nil {
		d.Title, d.Summary, d.Body, d.AuthorID = content.title, content.summary, content.body, authorOf(actor)
	}
	d.CategoryID, d.Audience = next.CategoryID, next.Audience
	if fresh {
		if err := s.store.InsertVersion(ctx, tx, *d); err != nil {
			return err
		}
		return s.store.SetDraft(ctx, tx, old.WorkspaceID, old.ID, d.VersionID)
	}
	return s.store.UpdateDraft(ctx, tx, *d, content != nil && d.ReviewState != nil)
}

func updateEvents(old, out Article, changed []string, before, after []ChainNode) []pending {
	pub := out.Status == kb.StatusPublished
	b, a := customerVisible(pub, old.Audience, effective(before)), customerVisible(pub, out.Audience, effective(after))
	if len(changed) == 0 {
		return nil
	}
	evs := []pending{{typ: evUpdated, a: out, before: b, after: a, changed: changed}}
	if b && !a {
		evs = append(evs, pending{typ: evUnpublished, a: out, before: b, after: a})
	}
	return evs
}

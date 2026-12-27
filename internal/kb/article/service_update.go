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

// lockSet reads the peek without a lock, takes the workspace guard lock when guarded(peek) says the write changes a guarded value (category or audience differs, or a restore), then the path lock of the language, then the category chains (the current category and the target one) share-locked root to
// leaf in one statement, then the article row: the order KB-05 expects. It returns errRetry when the category changed since the peek.
func (s *Service) lockSet(ctx context.Context, tx db.Tx, ws, id uuid.UUID, guarded func(Peek) bool, target ...uuid.UUID) (Article, error) {
	return s.lockSetPaths(ctx, tx, ws, id, guarded, true, target...)
}

// lockSetPaths is lockSet with the language path lock optional: a writer that changes no slug, category or path (the scopes) skips it. The
// order of the others is the same, so a skipped lock is a subsequence of the KB-06 order and cannot form a cycle.
func (s *Service) lockSetPaths(ctx context.Context, tx db.Tx, ws, id uuid.UUID, guarded func(Peek) bool, paths bool, target ...uuid.UUID) (Article, error) {
	pk, err := s.store.PeekArticle(ctx, tx, ws, id)
	if err != nil {
		return Article{}, err
	}
	if guarded != nil && guarded(pk) {
		if err = kb.LockGuard(ctx, tx, ws); err != nil {
			return Article{}, err
		}
	}
	if paths {
		if err = s.store.LockPaths(ctx, tx, ws, pk.Language); err != nil {
			return Article{}, err
		}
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
	old, err := s.lockSet(ctx, tx, ws, in.ID, changesGuarded(in), target...)
	if err != nil {
		return old, err
	}
	if old.DeletedAt != nil {
		return old, kb.NotFound("article")
	}
	if err = s.checkEditRights(ctx, actor, old, in, body != nil); err != nil {
		return old, err
	}
	if in.ExpectedVersion != old.Version {
		return old, s.conflict(ctx, tx, actor, old)
	}
	return s.apply(ctx, tx, actor, old, in, body)
}

// checkEditRights is the permission matrix of updateKbArticle: kb.author (own_only: the creator or owner) for content, title, tags, owner,
// slug and category; kb.publish ALONE only for the audience of a PUBLISHED article. kb.publish never grants editing the content.
func (s *Service) checkEditRights(ctx context.Context, actor reqctx.Actor, old Article, in UpdateInput, hasBody bool) error {
	audienceOnly := in.Audience != nil && *in.Audience != old.Audience && old.Status == kb.StatusPublished
	other := hasBody || in.Title != nil || in.Summary.Set || in.Category.Set || in.Slug != nil || in.Tags.Set || in.Owner.Set || in.ReviewDue.Set ||
		(in.Audience != nil && !audienceOnly)
	if other {
		if err := s.authz.Require(ctx, actor, AtomAuthor, scopeOf(actor, old), false); err != nil {
			return err
		}
	}
	if audienceOnly {
		return s.authz.Require(ctx, actor, AtomPublish, authz.Scope{}, false)
	}
	if !other {
		return s.authz.Require(ctx, actor, AtomAuthor, scopeOf(actor, old), false)
	}
	return nil
}

// changesGuarded is true when the update supplies a category or an audience that differs from the unlocked peek. The peek is not race-safe on its own: a
// concurrent change after it is still caught by the guard trigger, which try-locks the workspace guard and answers 40001 (whole-transaction retry).
func changesGuarded(in UpdateInput) func(Peek) bool {
	return func(pk Peek) bool {
		return in.Category.Set && !sameID(in.Category.Val, pk.CategoryID) || in.Audience != nil && *in.Audience != pk.Audience
	}
}

// kb:authoring

package article

import (
	"context"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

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
	if content != nil && old.Status == kb.StatusInReview {
		next.Status = kb.StatusDraft // a content edit withdraws the request for review (RULE-10): the draft version resets in writeDraft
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
	evs := updateEvents(old, out, changed, before, after)
	// RULE-6 and the update pseudo-code of F13 8.2: a published article that is or was public and changes audience, category or slug changes the site.
	if old.Status == kb.StatusPublished && (old.Audience == kb.AudiencePublic || out.Audience == kb.AudiencePublic) && hasAny(changed, "audience", "category_id", "slug") {
		if err = s.store.BumpSite(ctx, tx, old.WorkspaceID); err != nil { // kb_sites is the last lock, after the article row
			return out, err
		}
	}
	if old.Status != out.Status {
		evs = append(evs, pending{typ: evStatusChanged, a: out, internal: true,
			extra: map[string]any{"from": string(old.Status), "to": string(out.Status), "review_state": nil}})
	}
	return out, emitAll(ctx, tx, evs)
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
	evs := []pending{{typ: evUpdated, a: out, before: b, after: a, changed: changed, oldPath: old.Path}}
	if b && !a {
		evs = append(evs, pending{typ: evUnpublished, a: out, before: b, after: a, oldPath: old.Path})
	}
	return evs
}

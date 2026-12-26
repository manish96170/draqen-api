// kb:authoring

package article

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Delete is deleteKbArticle (RULE-12): a soft delete that unpublishes at once (a published article becomes a draft, an archived one stays
// archived, so a restore returns the state it had), translations and their group stay. kb.delete and expected_version are required.
func (s *Service) Delete(ctx context.Context, actor reqctx.Actor, in DeleteInput) error {
	if err := ValidateDelete(in); err != nil {
		return err
	}
	return s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		a, err := s.lockSet(ctx, tx, ws, in.ID, nil)
		if err != nil {
			return err
		}
		if a.DeletedAt != nil {
			return kb.NotFound("article")
		}
		if err = s.authz.Require(ctx, actor, AtomDelete, scopeOf(actor, a), false); err != nil {
			return err
		}
		if in.ExpectedVersion != a.Version {
			return s.conflict(ctx, tx, actor, a)
		}
		var chain []ChainNode
		if a.CategoryID != nil {
			if chain, err = s.store.Chain(ctx, tx, ws, *a.CategoryID); err != nil {
				return err
			}
		}
		published := a.Status == kb.StatusPublished
		wasLive := customerVisible(a.Status == kb.StatusPublished, a.Audience, effective(chain))
		now := clock.From(ctx).Now()
		if a.Version, err = s.store.SoftDelete(ctx, tx, ws, a.ID, now); err != nil {
			return err
		}
		if published && a.Audience == kb.AudiencePublic {
			if err = s.store.BumpSite(ctx, tx, ws); err != nil { // kb_sites is the last row lock, after the article row
				return err
			}
		}
		a.DeletedAt = &now
		if a.Status != kb.StatusArchived {
			a.Status = kb.StatusDraft
		}
		evs := []pending{{typ: evDeleted, a: a, before: wasLive, oldPath: a.Path}}
		if published {
			evs = append([]pending{{typ: evUnpublished, a: a, before: wasLive, oldPath: a.Path}}, evs...)
		}
		return emitAll(ctx, tx, evs)
	})
}

// Restore is restoreKbArticle (RULE-12): the article returns as a draft, or archived if it was. Its slug must still be free in the language
// and next to the child categories of its category (a taken slug is 409 slug_taken; the client sends a new one in in.Slug); a live article of the
// same translation group and language is 409 translation_exists. expected_version is required and positive (RULE-11). An article that
// has been in the trash for more than 90 days is gone for the caller.
func (s *Service) Restore(ctx context.Context, actor reqctx.Actor, in RestoreInput) (out Article, err error) {
	if in.Slug != "" && !kb.ValidSlug(in.Slug) {
		return out, fieldErr("slug", "invalid", "Use lower case letters, digits and single hyphens, at most 80 characters.")
	}
	if in.ExpectedVersion <= 0 {
		return out, fieldErr("expected_version", "required", "Required and positive.")
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) (err error) {
		out, err = s.restore(ctx, tx, actor, ws, in)
		return err
	})
	return out, err
}

func (s *Service) restore(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, in RestoreInput) (Article, error) {
	a, err := s.lockSet(ctx, tx, ws, in.ID, func(Peek) bool { return true })
	if err != nil {
		return a, err
	}
	if a.DeletedAt == nil || clock.From(ctx).Now().Sub(*a.DeletedAt) > TrashDays*24*time.Hour {
		return a, kb.NotFound("article")
	}
	if err = s.authz.Require(ctx, actor, AtomDelete, scopeOf(actor, a), false); err != nil {
		return a, err
	}
	if in.ExpectedVersion != a.Version {
		return a, s.conflict(ctx, tx, actor, a)
	}
	slug := a.Slug
	if in.Slug != "" {
		slug = in.Slug
	}
	if slug, err = s.freeSlug(ctx, tx, ws, a.Language, a.CategoryID, a.ID, slug, true); err != nil {
		return a, err
	}
	if _, err = s.store.Undelete(ctx, tx, ws, a.ID, slug); err != nil {
		return a, restoreConflict(err, slug)
	}
	out, err := s.store.GetForUpdate(ctx, tx, ws, a.ID)
	if err != nil {
		return out, err
	}
	if err = s.store.DropRedirects(ctx, tx, ws, out.Language, []string{out.Path}); err != nil {
		return out, err
	}
	return out, emitAll(ctx, tx, []pending{{typ: evUpdated, a: out, changed: []string{"deleted_at"}}})
}

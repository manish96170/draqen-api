// kb:authoring

package article

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Unpublish is unpublishKbArticle (RULE-8): a published article becomes a draft at once (readers see a 404), an archived one is restored to a
// draft. The published content stays as the working draft when there is no newer one, so nothing is lost; the schedule is cleared. kb.publish.
func (s *Service) Unpublish(ctx context.Context, actor reqctx.Actor, in TransitionInput) (Article, error) {
	return s.demoteAction(ctx, actor, in, kb.StatusDraft, "unpublish", func(a Article) bool {
		return a.Status == kb.StatusPublished || a.Status == kb.StatusArchived
	})
}

// Archive is archiveKbArticle (RULE-8): the same as Unpublish for a published article, and a draft or an article in review is archived too.
func (s *Service) Archive(ctx context.Context, actor reqctx.Actor, in TransitionInput) (Article, error) {
	return s.demoteAction(ctx, actor, in, kb.StatusArchived, "archive", func(a Article) bool { return a.Status != kb.StatusArchived })
}

func (s *Service) demoteAction(ctx context.Context, actor reqctx.Actor, in TransitionInput, to kb.Status, step string, from func(Article) bool) (Article, error) {
	if err := validVersion(in.ExpectedVersion); err != nil {
		return Article{}, err
	}
	return s.act(ctx, actor, action{id: in.ID, version: in.ExpectedVersion, need: s.needPublish, keep: true,
		allow: func(a Article) error {
			if !from(a) {
				return InvalidState(step, a.Status)
			}
			return nil
		},
		run: func(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, now time.Time) (Article, error) {
			return s.demote(ctx, tx, actor, ws, a, to, now, step)
		}})
}

// demote leaves the published state (never widens: the guard trigger does not fire, so no guard lock). The published version becomes
// superseded; with no open draft the published content is copied as the new working draft; a draft in review goes back to draft; the schedule
// is cleared by the same statement as the status.
func (s *Service) demote(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, a Article, to kb.Status, now time.Time, step string) (Article, error) {
	chain, err := s.chainOf(ctx, tx, a)
	if err != nil {
		return a, err
	}
	wasPublished := a.Status == kb.StatusPublished
	if wasPublished {
		if err = s.leavePublished(ctx, tx, actor, ws, a); err != nil {
			return a, err
		}
	}
	if a.Draft != nil && a.Draft.State == "in_review" {
		if err = s.store.ResetReview(ctx, tx, ws, a.Draft.VersionID); err != nil {
			return a, err
		}
	}
	var at *time.Time
	if to == kb.StatusArchived {
		at = &now
	}
	if _, err = s.store.Demote(ctx, tx, ws, a.ID, string(to), at); err != nil {
		return a, err
	}
	if wasPublished && a.Audience == kb.AudiencePublic {
		if err = s.store.BumpSite(ctx, tx, ws); err != nil {
			return a, err
		}
	}
	out, err := s.store.GetForUpdate(ctx, tx, ws, a.ID)
	if err != nil {
		return out, err
	}
	was := customerVisible(wasPublished, a.Audience, effective(chain))
	evs := []pending{{typ: evStatusChanged, a: out, internal: true, audit: step, extra: map[string]any{"from": string(a.Status), "to": string(out.Status)}}}
	if wasPublished {
		evs = append(evs, pending{typ: evUnpublished, a: out, before: was, oldPath: a.Path, extra: map[string]any{"article_id": out.ID}})
	}
	return out, emitAll(ctx, tx, evs)
}

func (s *Service) leavePublished(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, a Article) error {
	if a.PublishedVersionID == nil {
		return nil
	}
	if a.Draft == nil {
		id := s.newID()
		if err := s.store.CopyAsDraft(ctx, tx, ws, *a.PublishedVersionID, id, authorOf(actor)); err != nil {
			return err
		}
		if err := s.store.SetDraft(ctx, tx, ws, a.ID, id); err != nil {
			return err
		}
	}
	return s.store.Supersede(ctx, tx, ws, *a.PublishedVersionID)
}

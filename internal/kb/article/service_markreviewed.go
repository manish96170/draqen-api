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

// MarkReviewed is markKbArticleReviewed: the owner confirms a published article is still correct and its review date moves to now plus
// kb.review_due_days. kb.author (own_only: the creator or the owner). Metadata only: kb_article.updated names review_due_at.
func (s *Service) MarkReviewed(ctx context.Context, actor reqctx.Actor, in TransitionInput) (Article, error) {
	if err := validVersion(in.ExpectedVersion); err != nil {
		return Article{}, err
	}
	return s.act(ctx, actor, action{id: in.ID, version: in.ExpectedVersion,
		need: func(ctx context.Context, actor reqctx.Actor, a Article) error {
			return s.authz.Require(ctx, actor, AtomAuthor, scopeOf(actor, a), false)
		},
		allow: func(a Article) error {
			if a.Status != kb.StatusPublished {
				return InvalidState("mark_reviewed", a.Status)
			}
			return nil
		},
		run: func(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, now time.Time) (Article, error) {
			days, err := s.settings.ReviewDueDays(ctx, tx, ws)
			if err != nil {
				return a, err
			}
			if _, err = s.store.SetReviewDue(ctx, tx, ws, a.ID, now.Add(time.Duration(days)*24*time.Hour)); err != nil {
				return a, err
			}
			out, err := s.store.GetForUpdate(ctx, tx, ws, a.ID)
			if err != nil {
				return out, err
			}
			chain, err := s.chainOf(ctx, tx, out)
			if err != nil {
				return out, err
			}
			live := customerVisible(true, out.Audience, effective(chain))
			return out, emitAll(ctx, tx, []pending{{typ: evUpdated, a: out, before: live, after: live, changed: []string{"review_due_at"}, audit: "mark_reviewed"}})
		}})
}

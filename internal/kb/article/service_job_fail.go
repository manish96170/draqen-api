// kb:authoring

package article

import (
	"context"
	"errors"
	"time"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const evPublishFailed = "kb_article.publish_failed"

var gateReason = map[string]string{GateAudience: "audience_exceeds_category", GateEmptyBody: "empty_body", GateCategory: "category_missing",
	GateMachine: "machine_translation_unreviewed", GateReview: "review_required", GateSlug: "slug_conflict"}

// permanentReason maps an error that no retry can cure to the reason of kb_article.publish_failed. Gate failures never retry (RULE-7).
func permanentReason(err error) (string, bool) {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		return "", false
	}
	switch ae.Code {
	case apperr.CodeGateFailed:
		if g, ok := ae.Extensions["gate"].(map[string]any); ok {
			if t, _ := g["gate_type"].(string); gateReason[t] != "" {
				return gateReason[t], true
			}
		}
		return "empty_body", true
	case apperr.CodeEntitlementRequired:
		return "entitlement_missing", true
	case apperr.CodeForbidden:
		return ReasonPermissionLost, true
	}
	if len(ae.Fields) > 0 {
		switch ae.Fields[0].Code {
		case CodeBadCategory:
			return "category_missing", true
		case CodeNothingToPublish:
			return "empty_body", true
		}
	}
	return "", false
}

// failPublish clears the schedule and stages kb_article.publish_failed in the transaction of the locked row; a stale claim does nothing.
func (s *Service) failPublish(ctx context.Context, tx db.Tx, ref DueRef, reason string) error {
	a, _, _, ok, err := s.dueLocked(ctx, tx, ref)
	if err != nil || !ok {
		return err
	}
	return s.endSchedule(ctx, tx, ref, a, reason)
}

func (s *Service) endSchedule(ctx context.Context, tx db.Tx, ref DueRef, a Article, reason string) error {
	if _, err := s.store.ClearSchedule(ctx, tx, ref.WS, ref.ID); err != nil {
		return err
	}
	out, err := s.store.GetForUpdate(ctx, tx, ref.WS, ref.ID)
	if err != nil {
		return err
	}
	extra := map[string]any{"article_id": out.ID, "reason": reason, "scheduled_for": a.ScheduledPublishAt}
	if a.Draft != nil {
		extra["version_id"] = a.Draft.VersionID
	}
	if a.Status == kb.StatusArchived {
		extra["version_id"] = nil
	}
	return emitAll(ctx, tx, []pending{{typ: evPublishFailed, a: out, internal: true, audit: "publish_failed", extra: extra}})
}

// retryPublish records one transient failure: the schedule moves back by the backoff of that attempt and the claim finds it again once due.
// When the attempts or the window since the schedule first fell due are used up, it ends like a permanent failure (internal_error).
func (s *Service) retryPublish(ctx context.Context, tx db.Tx, ref DueRef, backoff []time.Duration, window time.Duration) error {
	a, st, now, ok, err := s.dueLocked(ctx, tx, ref)
	if err != nil || !ok {
		return err
	}
	first := *a.ScheduledPublishAt
	if st.FirstDue != nil {
		first = *st.FirstDue
	}
	if st.Attempts >= len(backoff) || now.Sub(first) > window {
		return s.endSchedule(ctx, tx, ref, a, ReasonInternalError)
	}
	_, err = s.store.RetryLater(ctx, tx, ref.WS, ref.ID, now.Add(backoff[st.Attempts]), st.Attempts+1)
	return err
}

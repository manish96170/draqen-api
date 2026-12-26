// kb:authoring

package article

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const evPublishFailed = "kb_article.publish_failed"

var gateReason = map[string]string{GateAudience: "audience_exceeds_category", GateEmptyBody: "empty_body", GateCategory: "category_missing",
	GateMachine: "machine_translation_unreviewed", GateReview: "review_required", GateSlug: "slug_conflict"}

// classification is why a fire failed for good. reason is the value of kb_article.publish_failed; gates are all failed gate types (the catalogue
// payload has one reason: the first failed gate in the fixed order of RULE-6 drives it, the others are logged and kept in the audit details).
type classification struct {
	reason string
	gates  []string
}

// classify maps an error that no retry can cure to its reason. Gate failures never retry (RULE-7); a disabled setting is permanent too (the
// spec names no retry for it). The second result is false for anything else (database, timeout): that is retried. A gate type this code does not
// know ends as internal_error and is logged, never guessed as another reason.
func classify(err error) (classification, bool) {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		return classification{}, false
	}
	switch ae.Code {
	case apperr.CodeGateFailed:
		g, _ := ae.Extensions["gate"].(map[string]any)
		types, _ := g["gate_types"].([]string)
		if len(types) == 0 {
			t, _ := g["gate_type"].(string)
			types = []string{t}
		}
		if r := gateReason[types[0]]; r != "" {
			return classification{r, types}, true
		}
		slog.Warn("kb: scheduled publish failed a gate this job does not know", "job_kind", PublishDueKind, "gate_types", types)
		return classification{ReasonInternalError, types}, true
	case apperr.CodeEntitlementRequired:
		return classification{reason: "entitlement_missing"}, true
	case apperr.CodeForbidden:
		return classification{reason: ReasonPermissionLost}, true
	case apperr.CodeSettingDisabled:
		return classification{reason: ReasonInternalError}, true
	}
	if len(ae.Fields) > 0 {
		switch ae.Fields[0].Code {
		case CodeBadCategory:
			return classification{reason: "category_missing"}, true
		case CodeNothingToPublish:
			return classification{reason: "empty_body"}, true
		}
	}
	return classification{}, false
}

// endSchedule clears the schedule and stages kb_article.publish_failed (audit outcome failure, actor the system) in the transaction of the
// locked row. scheduled_for is the time the member asked for (publish_first_due_at, set when scheduling; the retries move only
// scheduled_publish_at). version_id is the draft that was to be published; null when the article has no draft (an archived one).
func (s *Service) endSchedule(ctx context.Context, tx db.Tx, ref DueRef, a Article, st ScheduleState, c classification) error {
	if _, err := s.store.ClearSchedule(ctx, tx, ref.WS, ref.ID); err != nil {
		return err
	}
	out, err := s.store.GetForUpdate(ctx, tx, ref.WS, ref.ID)
	if err != nil {
		return err
	}
	for_ := *a.ScheduledPublishAt // the retries move this one; publish_first_due_at keeps the time the member asked for
	if st.FirstDue != nil {
		for_ = *st.FirstDue
	}
	var version *uuid.UUID
	if a.Draft != nil {
		version = &a.Draft.VersionID
	}
	extra := map[string]any{"article_id": out.ID, "version_id": version, "reason": c.reason, "scheduled_for": for_}
	if len(c.gates) > 1 {
		extra["gate_types"] = c.gates
	}
	return emitAll(ctx, tx, []pending{{typ: evPublishFailed, a: out, internal: true, audit: "publish_failed", outcome: "failure", extra: extra}})
}

// A retry does not bump kb_articles.version, so an ETag or cache key derived from the version shows the scheduled_publish_at of before the retry
// until the next real write (bookkeeping only: the claim and the job read the row, never the ETag).
// retryPublish records one transient failure. The schedule moves back by the backoff of that attempt (1, 2, 4, 8 minutes) and is claimed again
// once due, on the next tick after that. The attempts count from the first failure, not from the first due time (an outage that delayed the first
// attempt does not use them up), and the window is a hard bound on the SUM of the backoffs: an attempt that would be scheduled beyond it is not
// scheduled, the article ends now as internal_error. Real bound with the defaults: the fourth retry is due 15 minutes after the first failure
// and runs on the tick after it, so publish_failed arrives 15 to 17 minutes after the first failure (each attempt adds up to one tick of lag, so
// about 19 minutes at worst).
func (s *Service) retryPublish(ctx context.Context, tx db.Tx, ref DueRef, a Article, st ScheduleState, now time.Time, cause error, backoff []time.Duration, window time.Duration) error {
	slog.Warn("kb: scheduled publish failed, will retry", "workspace_id", ref.WS, "article_id", ref.ID, "job_kind", PublishDueKind, "attempt", st.Attempts+1, "error", cause.Error())
	var spent time.Duration
	for i := 0; i <= st.Attempts && i < len(backoff); i++ {
		spent += backoff[i]
	}
	if st.Attempts >= len(backoff) || spent > window {
		return s.endSchedule(ctx, tx, ref, a, st, classification{reason: ReasonInternalError})
	}
	return s.store.RetryLater(ctx, tx, ref.WS, ref.ID, now.Add(backoff[st.Attempts]), st.Attempts+1, Observed{a.ScheduledPublishAt, st.Attempts})
}

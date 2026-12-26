// kb:authoring

package article

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const (
	stateRequested = "requested"
	stateApproved  = "approved"
	stateChanges   = "changes_requested"
)

// SubmitReview is submitKbArticleForReview (RULE-9): a draft, or a published article with an open draft, goes to review. The draft version
// becomes in_review/requested; a draft article becomes in_review, a published one stays published. kb.author (own_only).
func (s *Service) SubmitReview(ctx context.Context, actor reqctx.Actor, in SubmitReviewInput) (Article, error) {
	if err := validVersion(in.ExpectedVersion); err != nil {
		return Article{}, err
	}
	if utf8.RuneCountInString(in.Note) > MaxNoteLen {
		return Article{}, fieldErr("note", "too_long", "At most 1000 characters.")
	}
	return s.act(ctx, actor, action{id: in.ID, version: in.ExpectedVersion,
		need: func(ctx context.Context, actor reqctx.Actor, a Article) error {
			return s.authz.Require(ctx, actor, AtomAuthor, scopeOf(actor, a), false)
		},
		allow: func(a Article) error {
			open := a.Status == kb.StatusDraft || a.Status == kb.StatusPublished
			if !open || a.Draft == nil || a.Draft.State != "draft" {
				return InvalidState("submit_review", a.Status)
			}
			return nil
		},
		run: func(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, _ time.Time) (Article, error) {
			return s.submit(ctx, tx, ws, a, in)
		}})
}

func (s *Service) submit(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, in SubmitReviewInput) (Article, error) {
	if in.ReviewerID != nil {
		ok, err := s.reviewers.IsReviewer(ctx, tx, ws, *in.ReviewerID)
		if err != nil {
			return a, err
		}
		if !ok {
			return a, fieldErr("reviewer_id", "not_reviewer", "The reviewer is not a member who holds kb.review.")
		}
	}
	var note *string
	if n := strings.TrimSpace(in.Note); n != "" {
		note = &n
	}
	if err := s.store.RequestReview(ctx, tx, ws, a.Draft.VersionID, in.ReviewerID, note); err != nil {
		return a, err
	}
	to := a.Status
	if a.Status == kb.StatusDraft {
		to = kb.StatusInReview
	}
	return s.setStatus(ctx, tx, a, to, stateRequested, in.ReviewerID, "submit_review")
}

// Review is reviewKbArticle (RULE-9, RULE-41): approve or request changes. kb.review, and the reviewer is never the author of the draft
// (four-eyes, 403 whatever other atoms the actor holds). Approval stores the content hash (RULE-10); the version returns to draft state.
func (s *Service) Review(ctx context.Context, actor reqctx.Actor, in ReviewInput) (Article, error) {
	if err := validVersion(in.ExpectedVersion); err != nil {
		return Article{}, err
	}
	if in.Decision != DecisionApprove && in.Decision != DecisionRequestChanges {
		return Article{}, fieldErr("decision", "invalid", "approve or request_changes.")
	}
	comment := strings.TrimSpace(in.Comment)
	switch {
	case utf8.RuneCountInString(comment) > MaxCommentLen:
		return Article{}, fieldErr("comment", "too_long", "At most 2000 characters.")
	case in.Decision == DecisionRequestChanges && comment == "":
		return Article{}, CommentRequired()
	}
	return s.act(ctx, actor, action{id: in.ID, version: in.ExpectedVersion,
		need: func(ctx context.Context, actor reqctx.Actor, a Article) error {
			if err := s.authz.Require(ctx, actor, AtomReview, authz.Scope{}, false); err != nil {
				return err
			}
			if a.Draft != nil && sameID(a.Draft.AuthorID, &actor.UserID) {
				return FourEyes()
			}
			return nil
		},
		allow: func(a Article) error {
			if a.Draft == nil || a.Draft.State != "in_review" || a.Draft.ReviewState == nil || *a.Draft.ReviewState != stateRequested {
				return InvalidState("review", a.Status)
			}
			return nil
		},
		run: func(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, _ time.Time) (Article, error) {
			return s.decide(ctx, tx, ws, actor, a, in.Decision, comment)
		}})
}

func (s *Service) decide(ctx context.Context, tx db.Tx, ws uuid.UUID, actor reqctx.Actor, a Article, decision, comment string) (Article, error) {
	state := stateApproved
	if decision == DecisionRequestChanges {
		state = stateChanges
	}
	var c *string
	if comment != "" {
		c = &comment
	}
	if err := s.store.DecideReview(ctx, tx, ws, a.Draft.VersionID, state, actor.UserID, c); err != nil {
		return a, err
	}
	to := a.Status
	if a.Status == kb.StatusInReview {
		to = kb.StatusDraft
	}
	return s.setStatus(ctx, tx, a, to, state, &actor.UserID, "review_"+decision)
}

// setStatus writes the article status (bumping its version) and re-reads the row. A moved status stages kb_article.status_changed with its
// audit row; a review that leaves the status as it is (a published article with an open draft) writes the audit row alone.
func (s *Service) setStatus(ctx context.Context, tx db.Tx, a Article, to kb.Status, review string, reviewer *uuid.UUID, what string) (Article, error) {
	if _, err := s.store.SetStatus(ctx, tx, a.WorkspaceID, a.ID, string(to)); err != nil {
		return a, err
	}
	out, err := s.store.GetForUpdate(ctx, tx, a.WorkspaceID, a.ID)
	if err != nil {
		return out, err
	}
	if a.Status == out.Status {
		return out, events.From(tx).AuditOnly(ctx, events.AuditRow{Action: evStatusChanged, Outcome: "success", Level: "log",
			Target:  events.EntityRef{Type: EntityType, ID: out.ID},
			Details: map[string]any{"category": "data", "reason": what}})
	}
	extra := map[string]any{"from": string(a.Status), "to": string(out.Status), "review_state": review}
	if reviewer != nil {
		extra["reviewer_id"] = *reviewer
	}
	return out, emitAll(ctx, tx, []pending{{typ: evStatusChanged, a: out, internal: true, extra: extra, audit: what}})
}

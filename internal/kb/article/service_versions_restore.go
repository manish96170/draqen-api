// kb:authoring

package article

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// The 422 of a stored version whose body no longer passes the document rules (the schema moved on since it was saved).
const (
	CodeVersionBody = "kb.version_body_invalid"
	KeyVersionBody  = "kb.error.version_body_invalid"
)

// RestoreVersion is restoreKbVersion (RULE-2, F13-KB-08): the content of version VersionNo becomes a NEW working draft (version_no = max + 1);
// the category and audience of the new draft are those of the article head, never the old row's. It never publishes: the published version,
// the published content and the site are untouched. The old working draft is kept as a frozen draft row (its review is withdrawn). Restoring
// the working draft itself is a no-op: no row, no event, no version bump. An article in review goes back to draft, as a content edit does;
// a pending schedule is kept, and the review gate decides when it fires. kb.author (own_only); expected_version is required.
func (s *Service) RestoreVersion(ctx context.Context, actor reqctx.Actor, in RestoreVersionInput) (Article, error) {
	if err := validVersion(in.ExpectedVersion); err != nil {
		return Article{}, err
	}
	if in.VersionNo < 1 {
		return Article{}, fieldErr("version_no", "invalid", "Must be at least 1.")
	}
	return s.act(ctx, actor, action{id: in.ID, version: in.ExpectedVersion, noPath: true,
		need: func(ctx context.Context, actor reqctx.Actor, a Article) error {
			return s.authz.Require(ctx, actor, AtomAuthor, scopeOf(actor, a), false)
		},
		allow: func(Article) error { return nil },
		run: func(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, _ time.Time) (Article, error) {
			return s.restoreVersion(ctx, tx, actor, ws, a, in.VersionNo)
		}})
}

// restoreVersion note on the machine-translation flags: kb_articles.is_machine_translated_draft is only read into Article (no list filter or
// reader gates on it) and only cleared by a publish, so restore leaves it alone. The publish gate reads the DRAFT row: the new row copies
// machine_translated and starts with reviewed_human false, so a restored machine translation needs a human review again (RULE-6).
func (s *Service) restoreVersion(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, a Article, no int) (Article, error) {
	src, err := s.store.GetVersion(ctx, tx, ws, a.ID, no)
	if err != nil {
		return a, err
	}
	if a.Draft != nil && a.Draft.VersionNo == no {
		return a, nil
	}
	body, err := restoredBody(src)
	if err != nil {
		return a, err
	}
	if a.Draft != nil && a.Draft.State == "in_review" {
		if err = s.store.ResetReview(ctx, tx, ws, a.Draft.VersionID); err != nil {
			return a, err
		}
	}
	id := s.newID()
	if err = s.store.InsertRestored(ctx, tx, ws, a.ID, src.ID, id, authorOf(actor), a.CategoryID, a.Audience, body); err != nil {
		return a, err
	}
	if err = s.store.SetDraft(ctx, tx, ws, a.ID, id); err != nil {
		return a, err
	}
	next := a
	if a.Status != kb.StatusPublished {
		next.Title, next.Summary, next.Body = src.Title, src.Summary, body
		next.ETag = etagOf(next.Title, next.Summary, next.Body)
	}
	if a.Status == kb.StatusInReview {
		next.Status = kb.StatusDraft
	}
	if _, err = s.store.UpdateHead(ctx, tx, next); err != nil {
		return a, err
	}
	out, err := s.store.GetForUpdate(ctx, tx, ws, a.ID)
	if err != nil {
		return out, err
	}
	return out, emitAll(ctx, tx, restoreEvents(a, out, id, no))
}

// restoredBody runs the stored body through the document rules again: a body saved under an older schema may no longer validate (422).
func restoredBody(src Version) (Body, error) {
	if src.Body == nil {
		return emptyBody, nil
	}
	b, err := NormalizeBody(src.Body.JSON)
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Code == apperr.CodeValidationFailed {
		return Body{}, unprocessable("version_no", CodeVersionBody, KeyVersionBody, "The version body is no longer a valid document.")
	}
	return b, err
}

// restoreEvents is kb_article.version_restored (internal; the audit step is restore_version) and, when a review is withdrawn,
// kb_article.status_changed. No updated, published or version_created event: the published content does not change.
func restoreEvents(old, out Article, version uuid.UUID, from int) []pending {
	evs := []pending{{typ: evVersionRestored, a: out, internal: true, audit: "restore_version",
		extra: map[string]any{"article_id": out.ID, "version_id": version, "restored_from": from}}}
	if old.Status != out.Status {
		evs = append(evs, pending{typ: evStatusChanged, a: out, internal: true,
			extra: map[string]any{"from": string(old.Status), "to": string(out.Status), "review_state": nil}})
	}
	return evs
}

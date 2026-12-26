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
)

// writePublish swaps the versions and the head under the lock set the caller holds (RULE-6): the previous published version is superseded, the
// draft becomes the published one, the head takes its content, the schedule is cleared with the same statement (the claim function would
// claim it again otherwise) and a public article raises the content version of an enabled site. One row ends up published.
func (s *Service) writePublish(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, now time.Time, note *string) (Article, error) {
	d := a.Draft
	if a.PublishedVersionID != nil {
		if err := s.store.Supersede(ctx, tx, ws, *a.PublishedVersionID); err != nil {
			return a, err
		}
	}
	if err := s.store.PublishVersion(ctx, tx, ws, d.VersionID, note); err != nil {
		return a, err
	}
	due, err := s.reviewDue(ctx, tx, ws, a, now)
	if err != nil {
		return a, err
	}
	if _, err = s.store.PublishHead(ctx, tx, PublishWrite{Workspace: ws, Article: a.ID, Version: d.VersionID, Now: now, ReviewDue: due,
		ETag: etagOf(d.Title, d.Summary, d.Body)}); err != nil {
		return a, gateFromGuard(err)
	}
	if a.Audience == kb.AudiencePublic {
		if err = s.store.BumpSite(ctx, tx, ws); err != nil {
			return a, err
		}
	}
	return s.store.GetForUpdate(ctx, tx, ws, a.ID)
}

// reviewDue keeps an owner-set review date that lies in the future, else it is now plus kb.review_due_days (RULE-6).
func (s *Service) reviewDue(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, now time.Time) (time.Time, error) {
	if a.ReviewDueAt != nil && a.ReviewDueAt.After(now) {
		return *a.ReviewDueAt, nil
	}
	days, err := s.settings.ReviewDueDays(ctx, tx, ws)
	return now.Add(time.Duration(days) * 24 * time.Hour), err
}

// gateFromGuard answers the database backstop of RULE-4 (a category narrowed between the gate and the write) with the same gate_failed payload
// as the gate itself; any other error is returned as it is.
func gateFromGuard(err error) error {
	var ae *apperr.Error
	if !errors.As(guardError(err), &ae) || len(ae.Fields) == 0 || ae.Fields[0].Code != CodeAudienceExceeds {
		return err
	}
	return GateError([]GateFailure{{GateAudience, KeyAudienceExceeds, "The article is wider than its category.", miss("audience", "exceeds_category")}})
}

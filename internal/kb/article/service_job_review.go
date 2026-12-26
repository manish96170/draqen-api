// kb:authoring

package article

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

const evReviewDue = "kb_article.review_due"

// ReviewDue announces the published articles whose review date has passed: one kb_article.review_due per article and due date (the idempotency
// key holds the date, so a rerun or a second run announces nothing twice and a new date announces again). The article does not change. It scans the
// workspace of the run in keyset pages, one transaction each, with the claim renewed and ctx checked per page. Articles without an owner have
// no recipient: they are skipped and logged. Only dates within ReviewWindow (2 days: the job is daily, one missed run is covered) are announced, so a rerun repeats at most two days of already announced articles; older dates are counted and logged, not announced. The outbox has no read grant for the app role, so "already announced" cannot be asked of it.
func (j DueJobs) ReviewDue(ctx context.Context, run jobs.Run) error {
	if j.Svc == nil || run.Workspace == uuid.Nil {
		return ErrBadDeps
	}
	size := orDefault(j.ReviewPage, 500)
	win := j.ReviewWindow
	if win <= 0 {
		win = 2 * 24 * time.Hour
	}
	ctx = reqctx.WithActor(ctx, systemActor(run.Workspace))
	now := clock.From(ctx).Now()
	after, afterID, total := now.Add(-win), uuid.Nil, 0
	if err := j.Svc.logDropped(ctx, j.Placement, run.Workspace, after); err != nil {
		return err
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		rows, err := j.Svc.reviewPage(ctx, j.Placement, run.Workspace, now, after, afterID, size)
		if err != nil {
			return err
		}
		if len(rows) < size {
			return nil
		}
		last := rows[len(rows)-1]
		after, afterID, total = last.DueAt, last.ID, total+len(rows)
		beat(run, total)
	}
}

func (s *Service) logDropped(ctx context.Context, pl *tenancy.Placement, ws uuid.UUID, before time.Time) error {
	// only the band that crossed the window since the daily run before: [before-24h, before)
	return s.db.WithTx(ctx, db.AppTx(ws, pl), func(ctx context.Context, tx db.Tx) error {
		n, err := s.store.ReviewDueOlder(ctx, tx, ws, before.Add(-24*time.Hour), before)
		if err == nil && n > 0 {
			slog.Info("kb: overdue review dates left the announce window (announced earlier unless a run was missed)", "workspace_id", ws, "job_kind", ReviewDueKind, "dropped", n)
		}
		return err
	})
}

// reviewPage lists one keyset page (a read) and announces it: the whole page in one transaction, one sync_id. The outbox refuses a repeated key and
// that aborts the transaction, so a page that holds an already announced article (a rerun, or a second run) is announced again one article per
// transaction, a duplicate being the answer "already told".
func (s *Service) reviewPage(ctx context.Context, pl *tenancy.Placement, ws uuid.UUID, now, after time.Time, afterID uuid.UUID, size int) ([]ReviewDueRow, error) {
	var rows []ReviewDueRow
	err := s.db.WithTx(ctx, db.AppTx(ws, pl), func(ctx context.Context, tx db.Tx) (err error) {
		rows, err = s.store.ReviewDue(ctx, tx, ws, now, after, afterID, size)
		return err
	})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	err = s.db.WithTx(ctx, db.AppTx(ws, pl), func(ctx context.Context, tx db.Tx) error { return s.announce(ctx, tx, ws, now, rows) })
	if !errors.Is(err, events.ErrDuplicateEvent) {
		return rows, err
	}
	for _, r := range rows {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		err = s.db.WithTx(ctx, db.AppTx(ws, pl), func(ctx context.Context, tx db.Tx) error { return s.announce(ctx, tx, ws, now, []ReviewDueRow{r}) })
		if err != nil && !errors.Is(err, events.ErrDuplicateEvent) {
			return nil, err
		}
	}
	return rows, nil
}

// announce share-locks and re-reads each article (a writer that unpublished, deleted or re-dated it meanwhile is seen) and stages its event.
func (s *Service) announce(ctx context.Context, tx db.Tx, ws uuid.UUID, now time.Time, rows []ReviewDueRow) error {
	var tell []ReviewDueRow // every read comes before the first Emit (lock order: events last)
	for _, r := range rows {
		cur, found, err := s.store.ReviewDueShare(ctx, tx, ws, r.ID)
		if err != nil {
			return err
		}
		if !found || cur.DueAt.After(now) {
			continue
		}
		if cur.OwnerID == nil {
			slog.Info("kb: review_due has no owner to tell", "workspace_id", ws, "job_kind", ReviewDueKind)
			continue
		}
		tell = append(tell, cur)
	}
	for _, r := range tell {
		if err := s.emitReviewDue(ctx, tx, r); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) emitReviewDue(ctx context.Context, tx db.Tx, r ReviewDueRow) error {
	ent := events.EntityRef{Type: EntityType, ID: r.ID, Key: r.ID.String()}
	return events.From(tx).Emit(ctx, events.Event{
		Type: evReviewDue, Entity: ent, Visibility: "internal", Audience: events.Audience{Internal: true},
		IdempotencyKey: events.IKTimer(r.DueAt, r.ID.String()),
		OccurredAt:     r.DueAt,
		Payload:        map[string]any{"v": 1, "article_id": r.ID, "owner_id": *r.OwnerID, "due_at": r.DueAt.UTC()},
	})
}

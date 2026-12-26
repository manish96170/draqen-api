// kb:authoring

package article

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// schedule is RULE-7: publish_at must lie more than the minimum and at most the maximum after now (1 minute and 365 days by default), the
// gates run now (a failure is told at once; the due job runs them again with the latest draft) and the time replaces an earlier schedule. The
// article status does not change. Who scheduled is kept: the job publishes as that member.
func (s *Service) schedule(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, a Article, at, now time.Time) (Article, error) {
	lo, hi, err := s.settings.ScheduleWindow(ctx, tx, ws)
	if err != nil {
		return a, err
	}
	if !at.After(now.Add(lo)) || at.After(now.Add(hi)) {
		return a, ScheduleRange(!at.After(now.Add(lo)), lo, hi)
	}
	if _, err = s.checkPublish(ctx, tx, ws, a); err != nil {
		return a, err
	}
	at = at.UTC()
	if _, err = s.store.SetSchedule(ctx, tx, ws, a.ID, at, authorOf(actor)); err != nil {
		return a, err
	}
	out, err := s.store.GetForUpdate(ctx, tx, ws, a.ID)
	if err != nil {
		return out, err
	}
	return out, emitAll(ctx, tx, []pending{scheduleEvent(out, at, actor.UserID)})
}

// CancelSchedule is cancelKbSchedule: it clears the schedule. kb.publish. An article without a schedule is answered as it is (no write, no
// event): cancelling twice is not an error. A schedule is never left behind by a delete, unpublish or archive (they clear it themselves).
func (s *Service) CancelSchedule(ctx context.Context, actor reqctx.Actor, in CancelScheduleInput) (Article, error) {
	return s.act(ctx, actor, action{id: in.ID, need: s.needPublish, keep: true, allow: func(Article) error { return nil },
		run: func(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, _ time.Time) (Article, error) {
			if a.ScheduledPublishAt == nil {
				return a, nil
			}
			if _, err := s.store.ClearSchedule(ctx, tx, ws, a.ID); err != nil {
				return a, err
			}
			out, err := s.store.GetForUpdate(ctx, tx, ws, a.ID)
			if err != nil {
				return out, err
			}
			return out, events.From(tx).AuditOnly(ctx, events.AuditRow{Action: evScheduled, Outcome: "success", Level: "log",
				Target:  events.EntityRef{Type: EntityType, ID: out.ID},
				Details: map[string]any{"category": "data", "reason": "schedule_cancel"}})
		}})
}

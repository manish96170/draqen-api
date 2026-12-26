// kb:authoring

package article

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// jobTx runs fn in the tenant transaction of one article; errRetry (the category moved between the peek and the lock) runs it again.
func (s *Service) jobTx(ctx context.Context, pl *tenancy.Placement, ws uuid.UUID, fn func(ctx context.Context, tx db.Tx) error) error {
	for try := 0; try < maxAttempts; try++ {
		err := s.db.WithTx(reqctx.WithActor(ctx, systemActor(ws)), db.AppTx(ws, pl), fn)
		if !errors.Is(err, errRetry) {
			return guardError(err)
		}
	}
	return ErrBusy
}

// dueLocked takes the lock set of a publish (guard first: the status becomes published) and re-checks the claim on the LOCKED row: the
// article must be live and still scheduled for a time that has come. ok is false for a stale claim (published, cancelled, moved, deleted).
// The clock is the application clock (clock.From), the claim function uses the database clock: they may differ by a skew. A candidate the
// application clock does not yet see as due is skipped without a write and is claimed again on the next tick, so a skew costs at most one tick and
// never publishes early.
func (s *Service) dueLocked(ctx context.Context, tx db.Tx, ref DueRef) (a Article, st ScheduleState, now time.Time, ok bool, err error) {
	if a, err = s.lockSet(ctx, tx, ref.WS, ref.ID, func(Peek) bool { return true }); err != nil {
		return a, st, now, false, err
	}
	now = clock.From(ctx).Now()
	if a.DeletedAt != nil || a.ScheduledPublishAt == nil || a.ScheduledPublishAt.After(now) {
		return a, st, now, false, nil
	}
	st, err = s.store.ScheduleState(ctx, tx, ref.WS, ref.ID)
	return a, st, now, err == nil, err
}

func systemActor(ws uuid.UUID) reqctx.Actor {
	return reqctx.Actor{WorkspaceID: ws, MemberType: "internal", ActorType: "system"}
}

// jobActor is the member who scheduled, as the permission engine must see it (a user: system actors are allowed everything).
func jobActor(ws uuid.UUID, by uuid.UUID) reqctx.Actor {
	return reqctx.Actor{WorkspaceID: ws, UserID: by, ActorID: by, MemberType: "internal", ActorType: "user"}
}

// onBehalf is the actor of the audit row and the events of the publish: the system, acting for the member who scheduled (F13 8.2: run_as =
// scheduled_by). The failure rows stay on the plain system actor: nobody did anything.
func onBehalf(ws, by uuid.UUID) reqctx.Actor {
	return reqctx.Actor{WorkspaceID: ws, UserID: by, ActorID: by, OnBehalfOf: by, MemberType: "internal", ActorType: "system"}
}

// fireOne settles one claimed article in ONE transaction on its locked row: it publishes as the member who scheduled it, or, when that fails,
// classifies the failure against the same locked row and in the same transaction clears the schedule (a failure no retry cures) or pushes it back
// (anything else). Nothing is read before the lock, so a draft fixed meanwhile is never lost and the reason is never stale.
// If that transaction itself fails (database down, the event write refused), the schedule is parked by a minimal second write that needs no lock set,
// so the article stops being the oldest candidate of every tick; if even that fails the error is returned and logged by the caller.
func (s *Service) fireOne(ctx context.Context, pl *tenancy.Placement, ref DueRef, backoff []time.Duration, window time.Duration) error {
	err := s.jobTx(ctx, pl, ref.WS, func(ctx context.Context, tx db.Tx) error { return s.settle(ctx, tx, ref, backoff, window) })
	if err == nil || ctx.Err() != nil {
		return err
	}
	slog.Warn("kb: scheduled publish could not be settled; parking the schedule", "workspace_id", ref.WS, "article_id", ref.ID, "job_kind", PublishDueKind, "error", err.Error())
	return s.jobTx(ctx, pl, ref.WS, func(ctx context.Context, tx db.Tx) error { return s.park(ctx, tx, ref, backoff) })
}

// park pushes a due schedule back by the backoff of its next attempt without the lock set, so a failing article leaves the head of the claim. It writes
// only while the row still holds the schedule it read (a reschedule in the gap wins). After the last backoff it unschedules the article with a loud
// log and no event, because the settle transaction that would write the event is the one failing. Like a retry it does not bump the version.
func (s *Service) park(ctx context.Context, tx db.Tx, ref DueRef, backoff []time.Duration) error {
	st, err := s.store.ScheduleState(ctx, tx, ref.WS, ref.ID)
	if err != nil {
		return err
	}
	seen := Observed{st.At, st.Attempts}
	if st.Attempts >= len(backoff) {
		slog.Error("kb: scheduled publish cannot be settled and is unscheduled; the owner was not told", "workspace_id", ref.WS, "article_id", ref.ID, "job_kind", PublishDueKind, "attempts", st.Attempts)
		return s.store.EndStuck(ctx, tx, ref.WS, ref.ID, seen)
	}
	return s.store.RetryLater(ctx, tx, ref.WS, ref.ID, clock.From(ctx).Now().Add(backoff[st.Attempts]), st.Attempts+1, seen)
}

func (s *Service) settle(ctx context.Context, tx db.Tx, ref DueRef, backoff []time.Duration, window time.Duration) error {
	a, st, now, ok, err := s.dueLocked(ctx, tx, ref)
	if err != nil || !ok {
		return err
	}
	chain, out, err := s.firePublish(ctx, tx, a, st, now)
	if err == nil {
		// the events come last, after every read and write (lock order); a failure here fails the whole transaction
		return s.publishEvents(reqctx.WithActor(ctx, onBehalf(a.WorkspaceID, *st.By)), tx, a, out, chain)
	}
	if ctx.Err() != nil || isSerialization(err) {
		return err
	}
	if c, permanent := classify(err); permanent {
		return s.endSchedule(ctx, tx, ref, a, st, c)
	}
	return s.retryPublish(ctx, tx, ref, a, st, now, err, backoff, window)
}

func isSerialization(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "40001" || pe.Code == "40P01")
}

// firePublish checks the permission of the member who scheduled, the plan, the gates and the write inside a savepoint (a failure leaves the
// transaction usable for the failure write); the caller stages the events after it. A serialization failure is not recovered, the transaction
// runs again as a whole.
// A schedule without a scheduler (the column is NULL for rows scheduled before it existed) has nobody to publish as and fails closed as
// permission_lost: the spec's fallback to the article owner is not used, a publish must never run with an authority nobody exercised.
func (s *Service) firePublish(ctx context.Context, tx db.Tx, a Article, st ScheduleState, now time.Time) ([]ChainNode, Article, error) {
	if st.By == nil {
		return nil, a, forbidden()
	}
	if a.Draft == nil || a.Status == kb.StatusArchived {
		return nil, a, NothingToPublish()
	}
	if _, err := tx.Exec(ctx, "SAVEPOINT kb_due"); err != nil {
		return nil, a, err
	}
	chain, out, err := s.publishWrite(ctx, tx, jobActor(a.WorkspaceID, *st.By), a, now)
	if err != nil {
		if !isSerialization(err) {
			if _, rerr := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT kb_due"); rerr != nil {
				return nil, a, rerr
			}
		}
		return nil, a, err
	}
	_, err = tx.Exec(ctx, "RELEASE SAVEPOINT kb_due")
	return chain, out, err
}

func (s *Service) publishWrite(ctx context.Context, tx db.Tx, actor reqctx.Actor, a Article, now time.Time) ([]ChainNode, Article, error) {
	ws := a.WorkspaceID
	if err := s.authz.Require(reqctx.WithActor(ctx, actor), actor, AtomPublish, authz.Scope{}, false); err != nil {
		return nil, a, err
	}
	if err := s.entitled(ctx, tx, ws, FeatureKB); err != nil {
		return nil, a, err
	}
	if err := ctx.Err(); err != nil {
		return nil, a, err
	}
	chain, err := s.checkPublish(ctx, tx, ws, a)
	if err != nil {
		return nil, a, err
	}
	out, err := s.writePublish(ctx, tx, ws, a, now, nil)
	return chain, out, err
}

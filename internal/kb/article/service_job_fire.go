// kb:authoring

package article

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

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

func jobActor(ws uuid.UUID, by uuid.UUID) reqctx.Actor {
	return reqctx.Actor{WorkspaceID: ws, UserID: by, ActorID: by, MemberType: "internal", ActorType: "user"}
}

// fireOne settles one claimed article in its own transactions. The publish runs as the member who scheduled it, with the permission checked
// again (a member who lost kb.publish fails closed). A permanent failure (gate, plan, permission, category) clears the schedule and tells
// kb_article.publish_failed at once; anything else (database, lock timeout) is retried with backoff up to the window, then ends the same way.
func (s *Service) fireOne(ctx context.Context, pl *tenancy.Placement, ref DueRef, backoff []time.Duration, window time.Duration) error {
	err := s.jobTx(ctx, pl, ref.WS, func(ctx context.Context, tx db.Tx) error { return s.firePublish(ctx, tx, ref) })
	if err == nil || ctx.Err() != nil {
		return err
	}
	if reason, permanent := permanentReason(err); permanent {
		return s.jobTx(ctx, pl, ref.WS, func(ctx context.Context, tx db.Tx) error { return s.failPublish(ctx, tx, ref, reason) })
	}
	return s.jobTx(ctx, pl, ref.WS, func(ctx context.Context, tx db.Tx) error { return s.retryPublish(ctx, tx, ref, backoff, window) })
}

func (s *Service) firePublish(ctx context.Context, tx db.Tx, ref DueRef) error {
	a, st, now, ok, err := s.dueLocked(ctx, tx, ref)
	if err != nil || !ok {
		return err
	}
	if st.By == nil {
		return forbidden()
	}
	if a.Draft == nil || a.Status == kb.StatusArchived {
		return NothingToPublish()
	}
	actor := jobActor(ref.WS, *st.By)
	ctx = reqctx.WithActor(ctx, actor)
	if err = s.authz.Require(ctx, actor, AtomPublish, authz.Scope{}, false); err != nil {
		return err
	}
	if err = s.entitled(ctx, tx, ref.WS, FeatureKB); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	_, err = s.publishNow(ctx, tx, ref.WS, a, now, "")
	return err
}

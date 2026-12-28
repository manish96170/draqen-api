package authzinv

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authzepoch"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Test seams: the real implementations are authzepoch.Bump and the events unit of the transaction.
var (
	bumpFn = authzepoch.Bump
	emitFn = func(ctx context.Context, tx db.Tx, ev events.Event) error { return events.From(tx).Emit(ctx, ev) }
	sealed = func(tx db.Tx) bool { _, s := events.From(tx).SyncID(); return s }
)

// flush is the before-commit hook: one bump, then one event. A failure aborts the commit, so an access change never commits without its invalidation.
func (d *dirty) flush(ctx context.Context, tx db.Tx) error {
	reason, scopes, users := d.snapshot()
	if len(scopes) == 0 && len(users) == 0 {
		return nil
	}
	if sealed(tx) {
		return ErrSealedFirst
	}
	c := authzepoch.Change{Subjects: users}
	for _, s := range scopes {
		c.Roles = c.Roles || s.shared()
	}
	if err := bumpFn(ctx, tx, d.ws, c); err != nil {
		return err
	}
	if err := emitFn(ctx, tx, event(d.ws, reason, scopes, users)); err != nil {
		if errors.Is(err, events.ErrSealed) {
			return ErrSealedFirst
		}
		return err
	}
	return nil
}

// event: the change_log row (entity type "authz", channel sys) is read by every sys subscriber of the workspace and its payload carries user_ids (member
// ids, at most 100). The catalogue says sys carries config and authz invalidations and keeps customer connections to ws, issue, inbox and user rows; whether
// guests may read sys is not stated (open point, platform SSE not built yet). F26 sync must treat an unknown change_log entity type as ignorable.
func event(ws uuid.UUID, reason string, scopes []Scope, users []uuid.UUID) events.Event {
	if scopes == nil {
		scopes = []Scope{}
	}
	p := Payload{V: 1, Reason: reason, Scopes: scopes}
	if len(users) <= MaxUserIDs {
		p.UserIDs = users
	}
	return events.Event{
		Type: EventType, Entity: events.EntityRef{Type: "workspace", ID: ws}, Payload: p,
		IdempotencyKey: events.IKSync(0, 0),
		Change:         &events.ChangeSpec{EntityType: "authz", Action: "update", Channels: []string{SysChannel}},
	}
}

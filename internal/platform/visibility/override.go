package visibility

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// OverrideWindow: at most one security.override_used row per (actor, level) in this window on reads (01 4.4).
const (
	OverrideWindow = 5 * time.Minute
	overrideMax    = 4096
)

// LevelOverride is $level_override of L1b: true only for an internal member that holds security.level.override while the workspace
// setting security.admins_see_all is true. Any error, a missing setting or a value that is not a JSON true is false (fail closed).
// With the setting off nobody keeps the override here: the Owner exception of 01 4.4 needs the role identity (open question).
func LevelOverride(ctx context.Context, a authz.Authorizer, st settings.Service, q db.Querier, actor reqctx.Actor) (bool, error) {
	if isNil(a) || isNil(st) || actor.MemberType != "internal" || actor.IsSystem() {
		return false, nil
	}
	d, err := a.Can(ctx, actor, "security.level.override", authz.Scope{})
	if err != nil || !d.Allow {
		return false, err
	}
	r, err := st.Resolve(ctx, q, actor.WorkspaceID, "security.admins_see_all", settings.Context{UserID: actor.UserID})
	if err != nil {
		return false, err
	}
	var on bool
	if json.Unmarshal(r.Value, &on) != nil {
		return false, nil
	}
	return on, nil
}

// OverrideSink writes the security.override_used audit row (events.Unit.AuditOnly in the caller's module wiring).
type OverrideSink func(ctx context.Context, actor reqctx.Actor, level uuid.UUID) error

type overrideKey struct{ ws, user, level uuid.UUID }

type overrideCall struct {
	done chan struct{}
	err  error
}

// OverrideAuditor limits the audit of override reads to one row per (actor, level, 5 minutes) in this process; writes are always
// audited. A failed row is not remembered, so the next request tries again, and the failing caller gets the error.
type OverrideAuditor struct {
	clk  clock.Clock
	sink OverrideSink
	mu   sync.Mutex
	last map[overrideKey]time.Time
	busy map[overrideKey]*overrideCall
}

func NewOverrideAuditor(clk clock.Clock, sink OverrideSink) *OverrideAuditor {
	return &OverrideAuditor{clk: clk, sink: sink, last: map[overrideKey]time.Time{}, busy: map[overrideKey]*overrideCall{}}
}

// Record must be called for every row admitted only through the override. A non-nil error means the use is unaudited and the caller must
// not return the row.
func (o *OverrideAuditor) Record(ctx context.Context, actor reqctx.Actor, level uuid.UUID, write bool) error {
	if o == nil || isNil(o.sink) || o.clk == nil {
		return ErrBadDeps
	}
	if write {
		return o.sink(ctx, actor, level)
	}
	k, now := overrideKey{actor.WorkspaceID, actor.UserID, level}, o.clk.Now()
	o.mu.Lock()
	if t, ok := o.last[k]; ok && now.Sub(t) < OverrideWindow {
		o.mu.Unlock()
		return nil
	}
	if c, ok := o.busy[k]; ok {
		o.mu.Unlock()
		<-c.done
		return c.err
	}
	c := &overrideCall{done: make(chan struct{})}
	o.busy[k] = c
	o.mu.Unlock()
	c.err = o.sink(ctx, actor, level)
	o.mu.Lock()
	delete(o.busy, k)
	if c.err == nil {
		o.remember(k, now)
	}
	o.mu.Unlock()
	close(c.done)
	return c.err
}

func (o *OverrideAuditor) remember(k overrideKey, now time.Time) {
	if len(o.last) >= overrideMax {
		for key, t := range o.last {
			if now.Sub(t) >= OverrideWindow {
				delete(o.last, key)
			}
		}
	}
	if len(o.last) < overrideMax {
		o.last[k] = now
	}
}

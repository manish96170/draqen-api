package testkit

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

var (
	_ clock.Clock          = (*Clock)(nil)
	_ authz.Authorizer     = (*Authorizer)(nil)
	_ authz.Plan           = (*Plan)(nil)
	_ authz.SnapshotLoader = (*Snapshots)(nil)
	_ entitlements.Service = (*Entitlements)(nil)
	_ usage.Meter          = (*Usage)(nil)
	_ flags.Service        = (*Flags)(nil)
	_ obs.Metrics          = (*Metrics)(nil)
)

// Clock is a fake clock that only moves when told to.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

func NewClock(start time.Time) *Clock { return &Clock{now: start.UTC()} }

func (c *Clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }

func (c *Clock) Advance(d time.Duration) { c.mu.Lock(); c.now = c.now.Add(d); c.mu.Unlock() }

// Authorizer allows everything unless an atom is in Deny.
type Authorizer struct{ Deny map[string]bool }

func (a *Authorizer) Can(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope) (authz.Decision, error) {
	if a.Deny[atom] {
		return authz.Decision{Reason: "no_grant"}, nil
	}
	return authz.Decision{Allow: true, Reason: "ok"}, nil
}

func (a *Authorizer) Require(ctx context.Context, act reqctx.Actor, atom string, res authz.Scope, _ bool) error {
	d, _ := a.Can(ctx, act, atom, res)
	if !d.Allow {
		return errDenied
	}
	return nil
}

func (a *Authorizer) Plan(context.Context, reqctx.Actor, string) (authz.Plan, error) {
	return &Plan{}, nil
}

func (a *Authorizer) Explain(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope) (authz.Explanation, error) {
	return authz.Explanation{Atom: atom, Decision: authz.Decision{Allow: true, Reason: "ok"}}, nil
}

func (a *Authorizer) Invalidate(uuid.UUID) {}

// Plan is an allow-all plan.
type Plan struct{ Deny bool }

func (p *Plan) Trivial() (bool, bool) { return !p.Deny, p.Deny }

func (p *Plan) Clauses() int { return 0 }

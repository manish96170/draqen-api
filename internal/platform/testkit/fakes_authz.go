package testkit

import (
	"context"
	"net/http"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Authorizer allows everything except the atoms passed to DenyAtoms; Can, Require, Plan and Explain share one decision.
// With Members set it behaves like the real engine: the decision cache is keyed by atom and validated against the epoch pair of the
// transaction in ctx (db.TxInfo), and a non-system actor outside a transaction gets authz.ErrNoTxContext. Safe for concurrent use.
type Authorizer struct {
	Members *Members
	mu      sync.Mutex
	deny    map[string]bool
	cache   map[ckey]centry
	loads   int
}

type ckey struct {
	ws, user uuid.UUID
	atom     string
}

type centry struct {
	epochs reqctx.Epochs
	d      authz.Decision
}

func (a *Authorizer) DenyAtoms(atoms ...string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.deny == nil {
		a.deny = map[string]bool{}
	}
	for _, x := range atoms {
		a.deny[x] = true
	}
}

// Loads counts decisions computed instead of served from the cache.
func (a *Authorizer) Loads() int { a.mu.Lock(); defer a.mu.Unlock(); return a.loads }

func (a *Authorizer) compute(actor reqctx.Actor, atom string) authz.Decision {
	if a.deny[atom] || (a.Members != nil && a.Members.Denied(actor.WorkspaceID, actor.UserID, atom)) {
		return authz.Decision{Reason: "no_grant"}
	}
	return authz.Decision{Allow: true, Reason: "ok"}
}

func (a *Authorizer) decide(ctx context.Context, actor reqctx.Actor, atom string) (authz.Decision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Members == nil {
		return a.compute(actor, atom), nil
	}
	ti, ok := db.TxInfoFrom(ctx)
	if !ok {
		if actor.ActorType != "system" {
			return authz.Decision{}, authz.ErrNoTxContext
		}
		return a.compute(actor, atom), nil
	}
	ep := ti.Epochs
	if actor.WorkspaceID != ti.Workspace || actor.UserID != ti.User {
		ep = a.Members.Epochs(actor.WorkspaceID, actor.UserID)
	}
	key := ckey{actor.WorkspaceID, actor.UserID, atom}
	if e, hit := a.cache[key]; hit && e.epochs == ep {
		return e.d, nil
	}
	if a.cache == nil {
		a.cache = map[ckey]centry{}
	}
	a.loads++
	d := a.compute(actor, atom)
	a.cache[key] = centry{ep, d}
	return d, nil
}

func (a *Authorizer) Can(ctx context.Context, actor reqctx.Actor, atom string, _ authz.Scope) (authz.Decision, error) {
	return a.decide(ctx, actor, atom)
}

// Require returns a 404 not_found error when hide, else 403 forbidden, as the real Require does.
func (a *Authorizer) Require(ctx context.Context, actor reqctx.Actor, atom string, _ authz.Scope, hide bool) error {
	d, err := a.decide(ctx, actor, atom)
	if err != nil || d.Allow {
		return err
	}
	if hide {
		return &apperr.Error{Code: apperr.CodeNotFound, Status: http.StatusNotFound}
	}
	return &apperr.Error{Code: apperr.CodeForbidden, Status: http.StatusForbidden}
}

func (a *Authorizer) Plan(ctx context.Context, actor reqctx.Actor, atom string) (authz.Plan, error) {
	d, err := a.decide(ctx, actor, atom)
	if err != nil {
		return nil, err
	}
	return &Plan{Deny: !d.Allow}, nil
}

func (a *Authorizer) Explain(ctx context.Context, actor reqctx.Actor, atom string, _ authz.Scope) (authz.Explanation, error) {
	d, err := a.decide(ctx, actor, atom)
	return authz.Explanation{Atom: atom, Decision: d}, err
}

func (a *Authorizer) Invalidate(ws uuid.UUID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k := range a.cache {
		if k.ws == ws {
			delete(a.cache, k)
		}
	}
}

func (a *Authorizer) InvalidateActor(ws, user uuid.UUID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k := range a.cache {
		if k.ws == ws && k.user == user {
			delete(a.cache, k)
		}
	}
}

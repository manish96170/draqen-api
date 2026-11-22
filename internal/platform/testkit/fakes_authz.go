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
// Safe for concurrent use; the zero value is ready.
type Authorizer struct {
	mu   sync.Mutex
	deny map[string]bool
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

func (a *Authorizer) decide(atom string) authz.Decision {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.deny[atom] {
		return authz.Decision{Reason: "no_grant"}
	}
	return authz.Decision{Allow: true, Reason: "ok"}
}

func (a *Authorizer) Can(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope) (authz.Decision, error) {
	return a.decide(atom), nil
}

// Require returns a 404 not_found error when hide, else 403 forbidden, as the real Require does.
func (a *Authorizer) Require(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope, hide bool) error {
	if a.decide(atom).Allow {
		return nil
	}
	if hide {
		return &apperr.Error{Code: apperr.CodeNotFound, Status: http.StatusNotFound}
	}
	return &apperr.Error{Code: apperr.CodeForbidden, Status: http.StatusForbidden}
}

func (a *Authorizer) Plan(_ context.Context, _ reqctx.Actor, atom string) (authz.Plan, error) {
	return &Plan{Deny: !a.decide(atom).Allow}, nil
}

func (a *Authorizer) Explain(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope) (authz.Explanation, error) {
	return authz.Explanation{Atom: atom, Decision: a.decide(atom)}, nil
}

func (a *Authorizer) Invalidate(uuid.UUID)           {}
func (a *Authorizer) InvalidateActor(_, _ uuid.UUID) {}

// Plan is an allow-all plan, or a deny-all plan when Deny is set.
type Plan struct{ Deny bool }

func (p *Plan) Trivial() (bool, bool) { return !p.Deny, p.Deny }

func (p *Plan) Clauses() int { return 0 }

// AtomRegistry knows exactly the listed atoms.
type AtomRegistry map[string]bool

func (r AtomRegistry) Has(atom string) bool { return r[atom] }

// Snapshots returns empty active snapshots at the fixed epoch pair E.
type Snapshots struct{ E reqctx.Epochs }

func (s *Snapshots) Workspace(_ context.Context, _ db.Querier, ws uuid.UUID) (*authz.WorkspaceSnapshot, error) {
	return &authz.WorkspaceSnapshot{WorkspaceID: ws, RolesEpoch: s.E.Roles}, nil
}

func (s *Snapshots) Actor(_ context.Context, _ db.Querier, ws, u uuid.UUID) (*authz.ActorSnapshot, error) {
	return &authz.ActorSnapshot{WorkspaceID: ws, UserID: u, Epochs: s.E, Status: "active"}, nil
}

func (s *Snapshots) Epochs(context.Context, db.Querier, uuid.UUID, uuid.UUID) (reqctx.Epochs, error) {
	return s.E, nil
}

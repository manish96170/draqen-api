package testkit

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Plan is an allow-all plan, or a deny-all plan when Deny is set.
type Plan struct{ Deny bool }

func (p *Plan) Trivial() (bool, bool) { return !p.Deny, p.Deny }

func (p *Plan) Clauses() int { return 0 }

// Terms is one unconditional term: all for the allow-all plan, none for the deny-all plan (additive, F00-U10).
func (p *Plan) Terms() []authz.Term {
	if p.Deny {
		return []authz.Term{{Kind: authz.TermNone}}
	}
	return []authz.Term{{Kind: authz.TermAll}}
}

// AtomRegistry knows exactly the listed atoms.
type AtomRegistry map[string]bool

func (r AtomRegistry) Has(atom string) bool { return r[atom] }

// Snapshots returns empty active snapshots at the fixed epoch pair E.
type Snapshots struct{ E reqctx.Epochs }

func (s *Snapshots) Workspace(_ context.Context, _ db.Querier, ws uuid.UUID) (*authz.WorkspaceSnapshot, error) {
	return &authz.WorkspaceSnapshot{WorkspaceID: ws, RolesEpoch: s.E.Roles, Status: "active"}, nil
}

func (s *Snapshots) Actor(_ context.Context, _ db.Querier, ws, u uuid.UUID) (*authz.ActorSnapshot, error) {
	return &authz.ActorSnapshot{WorkspaceID: ws, UserID: u, Epochs: s.E, Status: "active", UserStatus: "active", MemberType: "internal"}, nil
}

func (s *Snapshots) Epochs(context.Context, db.Querier, uuid.UUID, uuid.UUID) (reqctx.Epochs, error) {
	return s.E, nil
}

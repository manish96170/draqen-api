package authz

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// Attrs feed conditions.
type Attrs struct {
	CreatorID, ReporterID, CustomerID uuid.UUID
	AssigneeIDs                       []uuid.UUID
	StatusCategory                    string
}

// Scope gives the resource coordinates for Can; zero fields mean "not applicable".
type Scope struct {
	TeamID, ProjectID, IssueTypeID, CustomerID uuid.UUID
	LabelIDs                                   []uuid.UUID
	Transition                                 *struct{ From, To uuid.UUID }
	FieldKey                                   string
	Attrs                                      Attrs
}

// Match explains one grant that contributed to a decision.
type Match struct {
	AssignmentID, RoleID, CellID uuid.UUID
	ScopeChain                   []string
	Source                       string
}

// Decision.Reason: "ok","user_suspended","entitlement_required","member_type_ceiling","credential_scope","explicit_deny",
// "no_grant","setting_disabled","workspace_inactive","view_as_write_blocked".
type Decision struct {
	Allow   bool
	Reason  string
	Matched []Match
	Feature string // set when Reason == entitlement_required
	Setting string // set when Reason == setting_disabled
}

type Explanation struct {
	Atom     string
	Decision Decision
	Steps    []string // the 01 4.2 steps that fired, in order
}

// Plan is the compiled L3 plus the context needed by layers.
type Plan interface {
	Trivial() (allowAll bool, denyAll bool)
	Clauses() int
}

type Authorizer interface {
	Can(ctx context.Context, actor reqctx.Actor, atom string, res Scope) (Decision, error)
	// Require = Can + deny converted to *apperr.Error (404 when hide, else 403 with extensions.why if actor holds authz.explain.self).
	Require(ctx context.Context, actor reqctx.Actor, atom string, res Scope, hide bool) error
	Plan(ctx context.Context, actor reqctx.Actor, atom string) (Plan, error) // memoised per (ws,user,authz_version,atom)
	Explain(ctx context.Context, target reqctx.Actor, atom string, res Scope) (Explanation, error)
	Invalidate(ws uuid.UUID) // called on authz_version bump events
}

// WorkspaceSnapshot: roles, cells, teams, closure, closed-field sets; key (ws, authz_version).
type WorkspaceSnapshot struct {
	WorkspaceID  uuid.UUID
	AuthzVersion int64
}

// ActorSnapshot: assignments, groups, team memberships, role ids, status, expires_at.
type ActorSnapshot struct {
	WorkspaceID, UserID uuid.UUID
	Status              string
	ExpiresAt           *time.Time
}

// SnapshotLoader is implemented by module identity (01).
type SnapshotLoader interface {
	Workspace(ctx context.Context, q db.Querier, ws uuid.UUID) (*WorkspaceSnapshot, error)
	Actor(ctx context.Context, q db.Querier, ws, user uuid.UUID) (*ActorSnapshot, error)
	Version(ctx context.Context, q db.Querier, ws uuid.UUID) (int64, error) // workspaces.authz_version, one indexed row
}

// Registry is the generated permission catalogue (internal/gen/permcat).
type Registry interface{ Has(atom string) bool }

type Deps struct {
	Snapshots    SnapshotLoader
	Entitlements entitlements.Service
	Settings     settings.Service
	Clock        clock.Clock
	Registry     Registry
}

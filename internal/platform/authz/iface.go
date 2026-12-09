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
	// OwnerException (additive, F00-U90) is true only when the allow passed the conditional gate through the Owner exception while the gating
	// setting was off. A catalogue without a conditional gate, or a snapshot without the owner flag, never sets it.
	OwnerException bool `json:"-"`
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
	// Terms is the read-only L3 term list for visibility.LayerProvider (additive, F00-U10, WAVE1-BATCH3 section 9 decision 1); see Term.
	Terms() []Term
}

type Authorizer interface {
	// Every method validates against the epoch pair of the transaction in ctx (db.TxInfoFrom, read from that transaction's own
	// app.set_context): a cache entry is served only when its pair equals it. Outside a tenant transaction (no TxInfo) a non-system actor
	// gets ErrNoTxContext (fail closed); an actor other than the one set_context ran for (Explain target, on_behalf_of) has its pair read
	// with SnapshotLoader.Epochs through TxInfo.Q, inside the same transaction.
	Can(ctx context.Context, actor reqctx.Actor, atom string, res Scope) (Decision, error)
	// Require = Can + deny converted to *apperr.Error (404 when hide, else 403 with extensions.why if actor holds authz.explain.self).
	Require(ctx context.Context, actor reqctx.Actor, atom string, res Scope, hide bool) error
	Plan(ctx context.Context, actor reqctx.Actor, atom string) (Plan, error) // memoised per (ws,user,roles_epoch,authz_epoch,atom)
	Explain(ctx context.Context, target reqctx.Actor, atom string, res Scope) (Explanation, error)
	Invalidate(ws uuid.UUID)            // drops every entry of ws; called on roles_epoch bump events
	InvalidateActor(ws, user uuid.UUID) // drops the entries of one member; called on authz_epoch bump events
}

// WorkspaceSnapshot: roles, cells, teams, closure, closed-field sets; cache key (WorkspaceID, RolesEpoch).
type WorkspaceSnapshot struct {
	WorkspaceID uuid.UUID
	RolesEpoch  int64
	// Additive (F00-U10): the data resolution steps 1, 3, 7 and 10 read (01 4.2, 4.3). Status is workspaces.status ("active").
	Status string
	Roles  []Role
	Teams  map[uuid.UUID]TeamNode
	Edges  []TransitionEdge
}

// ActorSnapshot: assignments, groups, team memberships, role ids, status, expires_at; cache key (WorkspaceID, UserID, RolesEpoch, SubjectEpoch).
type ActorSnapshot struct {
	WorkspaceID, UserID uuid.UUID
	Epochs              reqctx.Epochs
	Status              string
	ExpiresAt           *time.Time
	// Additive (F00-U10): Status is the membership status, UserStatus is users.status; MemberType is authoritative over the Actor value.
	UserStatus, MemberType     string
	CustomerID, OrganizationID uuid.UUID
	BaseRoleID                 uuid.UUID
	Assignments                []Assignment
	GroupIDs                   []uuid.UUID
	// IsOwner (additive, F00-U92) is true when the member's base role is owner; see snapshot_owner.go. A loader that does not set it denies the
	// Owner exception of a conditional gate.
	IsOwner bool
}

// SnapshotLoader is implemented by module identity (01). In a request the epoch pair comes from db.TxInfo (app.set_context of the current
// transaction); Epochs reads it for any other member or for System transactions, with the workspace row and the member row in one query.
type SnapshotLoader interface {
	Workspace(ctx context.Context, q db.Querier, ws uuid.UUID) (*WorkspaceSnapshot, error)
	Actor(ctx context.Context, q db.Querier, ws, user uuid.UUID) (*ActorSnapshot, error)
	Epochs(ctx context.Context, q db.Querier, ws, user uuid.UUID) (reqctx.Epochs, error)
}

// Registry is the generated permission catalogue (internal/gen/permcat).
type Registry interface{ Has(atom string) bool }

type Deps struct {
	Snapshots    SnapshotLoader
	Entitlements entitlements.Service
	Settings     settings.Service
	Clock        clock.Clock
	Registry     Registry
	// Additive (F00-U10), both optional at New and fail closed when needed: Errors renders Require (apperr imports authz, so authz cannot
	// import apperr; authzerr.Renderer is the adapter); Auditor writes the audit row of a denied security atom in its own transaction.
	Errors  ErrorRenderer
	Auditor Auditor
}

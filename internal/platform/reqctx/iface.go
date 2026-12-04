package reqctx

import (
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

type MemberType string // "internal" | "customer" | "guest"

type ActorType string // "user","api_key","app","rule","loop","integration","sync","import","system","share_link"

// Credential: Kind is "session"|"api_key"|"oauth"|"app_user"|"share_link"|"none".
type Credential struct {
	Kind            string
	ID              string
	Scopes          []string // "read","write","admin"
	TeamRestriction []uuid.UUID
	ExpiresAt       time.Time // zero = the credential does not expire (U83)
}

// Epochs is the authorization cache key pair returned by app.set_context in the same round trip (DEC-2, 01 3.1.2):
// Roles = workspaces.roles_epoch (shared role, group and policy state), Subject = workspace_members.authz_epoch (this member only).
// It is transaction state, never actor state: every WithTx/Read reads its own pair and hands it to the callback in db.TxInfo, because an
// epoch read by an earlier transaction (the tenancy step included) may already be stale. Zero means "not loaded".
type Epochs struct{ Roles, Subject int64 }

type Actor struct {
	WorkspaceID     uuid.UUID // uuid.Nil only for instance-level and pre-tenant requests
	UserID          uuid.UUID
	MemberType      MemberType // workers and system actors are always "internal"
	ActorType       ActorType
	ActorID         uuid.UUID // api key id, app user id, rule id ...; = UserID for "user"
	OnBehalfOf      uuid.UUID
	Credential      Credential
	SessionID       uuid.UUID
	ViewAsID        uuid.UUID // writes are blocked when set
	CustomerID      uuid.UUID
	OrganizationID  uuid.UUID
	IsInstanceAdmin bool
	Language        string // BCP-47
}

// Origin types: ui,api,mcp,cli,rule,loop,import,sync,git,chat,email,portal,scheduler,system,undo,macro,publish.
type Origin struct {
	Type   string
	RefID  uuid.UUID
	Client string
}

// Cost is the request cost accumulator; ratelimit.Cost is an alias (avoids the import cycle reqctx -> ratelimit -> router -> reqctx).
// Owner: U02 (methods in cost.go); U19 reads Total and Count after the handler for Limiter.Settle and the X-Complexity header.
// Safe for concurrent use; the zero value is ready.
type Cost struct {
	mu    sync.Mutex
	units float64
	items int
}

// Meta suppress values: "notifications","rules","webhooks","sla","sync","analytics".
type Meta struct {
	RequestID      string
	ChainID        uuid.UUID
	ChainDepth     int
	ChainRules     []uuid.UUID
	Origin         Origin
	Suppress       []string
	IdempotencyKey string
	IP, UserAgent  string
	Clock          clock.Clock
	Cost           *Cost
}

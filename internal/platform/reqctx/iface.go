package reqctx

import (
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
}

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
type Cost struct{ units float64 }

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

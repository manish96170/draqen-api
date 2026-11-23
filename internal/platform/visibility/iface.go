package visibility

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// Entity is "issue","comment","project","customer","document","notification", ...
type Entity string

type Mode string

const (
	List   Mode = "list"
	Get    Mode = "get"
	Count  Mode = "count"
	Search Mode = "search"
	Export Mode = "export"
	FanOut Mode = "fanout"
)

type Request struct {
	Actor        reqctx.Actor
	Atom         string // governing read atom: issue.read, comment.read.external, project.read ...
	Entity       Entity
	Alias        string // SQL alias of the entity table
	Mode         Mode
	AdminConsole bool // team-privacy bypass only for admin pickers, never issue lists
	// PinTeam is additive (F00-U11, 01 4.4 note (a)): the team the caller's filter pins; the composer proves it is visible or answers FALSE.
	PinTeam uuid.UUID
}

// Layer is one ANDed term, in this fixed order.
type Layer string

const (
	L1Teams      Layer = "l1_teams"
	L1bSecurity  Layer = "l1b_security"
	L1cOrg       Layer = "l1c_org"
	L2MemberType Layer = "l2_member_type"
	L3Permission Layer = "l3_permission"
)

type Meta struct {
	ViaOverrideColumn string
	Trivial           bool
}

// LayerProvider providers register at boot (modules/layers_register.go).
type LayerProvider interface {
	Layer() Layer
	Entities() []Entity
	Fragment(ctx context.Context, q db.Querier, req Request, snap *authz.ActorSnapshot) (sqlb.Fragment, Meta, error)
}

type Composed struct {
	Where       sqlb.Fragment // workspace_id = ws AND deleted_at IS NULL AND layers; callers add only their own filters
	DenyAll     bool          // L3 plan is FALSE: the handler returns an empty page without querying
	OverrideCol string        // boolean expression aliased via_override (L1b), "" when not applicable
	HiddenCount func(b *sqlb.Builder) string
}

type Composer interface {
	Compose(ctx context.Context, q db.Querier, req Request) (Composed, error)
}

// CustomerFilter is plugged into L2MemberType by module customers (05).
type CustomerFilter interface {
	Fragment(ctx context.Context, q db.Querier, customerID uuid.UUID, alias string) (sqlb.Fragment, error)
}

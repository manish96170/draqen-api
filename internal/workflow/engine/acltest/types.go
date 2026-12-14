package acltest

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

// Labels of the fixed subjects. The suite maps each to a stable uuid (ID); an implementation creates the role, group or user of that id.
const (
	RoleDev, RoleQA = "role-dev", "role-qa"
	GroupOps        = "group-ops"
	UserDev, UserQA = "user-dev", "user-qa" // dev holds RoleDev; qa holds RoleQA and GroupOps
	UserNobody      = "user-nobody"         // an active internal member holding only a base role no case names
	UserCustomer    = "user-customer"       // an active customer member
	UserGone        = "user-gone"           // not an active member of the workspace
)

type Subject struct {
	Kind   string // role | group | member_type
	Ref    string // a role or group label, or internal|customer|guest
	Effect string // allow | deny
}

// Edge connects status indexes 0..2 of the world; From -1 is the wildcard edge (NULL, to). Disabled edges are not part of any case: the
// reader sees only enabled ones (RULE-9), so they are the loader's business and are tested there.
type Edge struct {
	From, To   int
	Restricted bool
	Subjects   []Subject
}

// Case is one scenario: the edges of the workflow, the acting user, the move and the expected answer. Decoys are role assignments that must
// not count: a role assigned at the scope of another team, a revoked assignment and an expired one.
type Case struct {
	Name     string
	Edges    []Edge
	User     string
	From, To int // From -1 is a create
	Decoys   []string
	// Inherited are roles of User assigned at the scope of the parent team of the case team; NoInherit sets team.inherit.access=false on the case team.
	Inherited []string
	NoInherit bool
	Want      bool
}

// HiddenCase: status_visibility rows (hidden for the subject) and the statuses expected to be hidden for User.
type HiddenCase struct {
	Name      string
	Rows      []HiddenRow
	User      string
	Inherited []string
	NoInherit bool
	Want      []int
}

type HiddenRow struct {
	Status  int
	Subject Subject
}

// Instance is what a factory returns for one case: the reader and the querier, actor and ids to call it with. Within, when set, runs the call
// inside the implementation's own tenant transaction (it hands over the context and querier to use); otherwise Q is used as is.
type Instance struct {
	Reader engine.AclReader
	Q      db.Querier
	// Hidden is the engine's HiddenStatusIDs for the actor and team (RunHidden only).
	Hidden   func(ctx context.Context, q db.Querier) (map[uuid.UUID]struct{}, error)
	Within   func(fn func(ctx context.Context, q db.Querier) error) error
	Actor    reqctx.Actor
	Team     uuid.UUID
	Workflow uuid.UUID
	Statuses [3]uuid.UUID
}

// Factory builds the world of a case in the implementation's own store. It may call t.Fatal.
type Factory func(t *testing.T, c Case) Instance

// ID is the stable uuid of a label.
func ID(label string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte("f0603:"+label)) }

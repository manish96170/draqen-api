//go:build dbtest

package customers_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/gen/permcat"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/authz/authzerr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// The REAL authorizer (internal/platform/authz with the generated permission catalogue) over a fake snapshot loader: one role per persona.

type loader struct {
	roles map[uuid.UUID][]authz.Cell
	users map[uuid.UUID]string
}

func cell(atom string) authz.Cell {
	return authz.Cell{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(atom)), Atom: atom, Effect: "allow", ScopeType: "workspace"}
}

// scoped is an allow cell limited to one customer (the scope of a grant, F14 6.2).
func scoped(atom string, customer uuid.UUID) authz.Cell {
	c := cell(atom)
	c.ScopeType, c.ScopeID = "customer", customer
	return c
}

func (l *loader) Workspace(_ context.Context, _ db.Querier, ws uuid.UUID) (*authz.WorkspaceSnapshot, error) {
	s := &authz.WorkspaceSnapshot{WorkspaceID: ws, Status: "active"}
	for id, cells := range l.roles {
		s.Roles = append(s.Roles, authz.Role{ID: id, MemberType: "internal", Cells: cells})
	}
	return s, nil
}

func (l *loader) Actor(_ context.Context, _ db.Querier, ws, u uuid.UUID) (*authz.ActorSnapshot, error) {
	if _, ok := l.users[u]; !ok {
		return nil, nil
	}
	role := uuid.NewSHA1(uuid.NameSpaceOID, []byte("role/"+u.String()))
	return &authz.ActorSnapshot{WorkspaceID: ws, UserID: u, Status: "active", UserStatus: "active", MemberType: "internal", BaseRoleID: role,
		Assignments: []authz.Assignment{{ID: role, RoleID: role, ScopeType: "workspace", Source: "direct"}}}, nil
}

func (l *loader) Epochs(context.Context, db.Querier, uuid.UUID, uuid.UUID) (reqctx.Epochs, error) {
	return reqctx.Epochs{}, nil
}

func realAuth(ws uuid.UUID, personas map[string][]authz.Cell) (authz.Authorizer, *loader) {
	l := &loader{roles: map[uuid.UUID][]authz.Cell{}, users: map[uuid.UUID]string{}}
	for tag, cells := range personas {
		u := uid("p/" + tag + "/" + ws.String())
		l.roles[uuid.NewSHA1(uuid.NameSpaceOID, []byte("role/"+u.String()))] = cells
		l.users[u] = tag
	}
	return authz.New(authz.Deps{Snapshots: l, Entitlements: &testkit.Entitlements{Keys: map[string]bool{"customers": true, "core": true}}, Settings: &testkit.Settings{},
		Clock: clock.System(), Registry: permcat.Registry{}, Errors: authzerr.Renderer{}, Auditor: &testkit.AuditSink{}}), l
}

var (
	cRead  = cell(customers.AtomRead)
	cEdit  = cell(customers.AtomEdit)
	cNew   = cell(customers.AtomCreate)
	cFinR  = cell(customers.AtomFinancialRead)
	cFinE  = cell(customers.AtomFinancialEdit)
	people = map[string][]authz.Cell{
		"admin":   {cRead, cEdit, cNew, cFinR, cFinE},
		"sales":   {cRead, cEdit, cNew},
		"viewer":  {cRead},
		"finread": {cRead, cFinR},
		"nogrant": {},
		"custmem": {cRead},
	}
)

//go:build dbtest

package article_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen/permcat"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/authz/authzerr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// The REAL authorizer (internal/platform/authz with the generated permission catalogue) over a fake snapshot loader: roles are cells of
// atoms with the conditions of the catalogue (kb.author is own_only), users hold one role each.

type persona struct {
	user  uuid.UUID
	role  []authz.Cell
	mtype string
}

type loader struct {
	ws    uuid.UUID
	roles map[uuid.UUID][]authz.Cell
	users map[uuid.UUID]persona
}

func cell(atom string, conds ...authz.Cond) authz.Cell {
	return authz.Cell{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(atom)), Atom: atom, Effect: "allow", ScopeType: "workspace", Conds: conds}
}

func (l *loader) Workspace(_ context.Context, _ db.Querier, ws uuid.UUID) (*authz.WorkspaceSnapshot, error) {
	s := &authz.WorkspaceSnapshot{WorkspaceID: ws, Status: "active"}
	for id, cells := range l.roles {
		mt := "internal"
		if len(cells) > 0 && cells[0].Atom == "kb.read" && len(cells) == 1 {
			mt = "customer"
		}
		s.Roles = append(s.Roles, authz.Role{ID: id, MemberType: mt, Cells: cells})
	}
	return s, nil
}

func (l *loader) Actor(_ context.Context, _ db.Querier, ws, u uuid.UUID) (*authz.ActorSnapshot, error) {
	p, ok := l.users[u]
	if !ok {
		return nil, nil
	}
	role := uuid.NewSHA1(uuid.NameSpaceOID, []byte("role/"+p.user.String()))
	return &authz.ActorSnapshot{WorkspaceID: ws, UserID: u, Status: "active", UserStatus: "active", MemberType: p.mtype, BaseRoleID: role,
		Assignments: []authz.Assignment{{ID: role, RoleID: role, ScopeType: "workspace", Source: "direct"}}}, nil
}

func (l *loader) Epochs(context.Context, db.Querier, uuid.UUID, uuid.UUID) (reqctx.Epochs, error) {
	return reqctx.Epochs{}, nil
}

// realAuth builds the engine; the personas are named by the tag of the user id and listed in atoms.
func realAuth(ws uuid.UUID, users map[string][]authz.Cell) (authz.Authorizer, *loader) {
	l := &loader{ws: ws, roles: map[uuid.UUID][]authz.Cell{}, users: map[uuid.UUID]persona{}}
	for tag, cells := range users {
		u := uid("p/" + tag + "/" + ws.String())
		role := uuid.NewSHA1(uuid.NameSpaceOID, []byte("role/"+u.String()))
		l.roles[role] = cells
		mt := "internal"
		if strings.HasPrefix(tag, "cust") {
			mt = "customer"
		}
		l.users[u] = persona{user: u, role: cells, mtype: mt}
	}
	return authz.New(authz.Deps{Snapshots: l, Entitlements: &testkit.Entitlements{Keys: map[string]bool{"kb": true}}, Settings: &testkit.Settings{},
		Clock: clock.System(), Registry: permcat.Registry{}, Errors: authzerr.Renderer{}, Auditor: &testkit.AuditSink{}}), l
}

// as is the actor of a persona tag.
func as(ws uuid.UUID, tag string) reqctx.Actor {
	u := uid("p/" + tag + "/" + ws.String())
	mt := reqctx.MemberType("internal")
	if strings.HasPrefix(tag, "cust") {
		mt = "customer"
	}
	a := reqctx.Actor{WorkspaceID: ws, UserID: u, ActorID: u, MemberType: mt, ActorType: "user"}
	if mt == "customer" {
		a.CustomerID = uid("c1/" + ws.String())
	}
	return a
}

func (r *rig) member(t *testing.T, ws uuid.UUID, tag string) {
	t.Helper()
	u := uid("p/" + tag + "/" + ws.String())
	r.owner(t, ws, `ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES ('`+u.String()+`', 'human', '`+tag+`-:WS:@example.test', 'u', now());
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at)
  VALUES (gen_random_uuid(), ':WS:', '`+u.String()+`', 'internal', md5(':WS:' || 'r')::uuid, 'active', now())`)
}

var (
	cellsAuthor    = []authz.Cell{cell(article.AtomAuthor, authz.Cond{Op: "own_only"}), cell(article.AtomReadInternal), cell(article.AtomRead)}
	cellsPublisher = []authz.Cell{cell(article.AtomPublish), cell(article.AtomReadInternal), cell(article.AtomRead)}
	cellsDeleter   = []authz.Cell{cell(article.AtomDelete)}
	cellsReader    = []authz.Cell{cell(article.AtomRead), cell(article.AtomReadInternal)}
	cellsCustomer  = []authz.Cell{cell(article.AtomRead)}
	cellsCatMgr    = []authz.Cell{cell("kb.category.manage")}
)

// realRig is a rig with the real authorizer and members for every persona.
func realRig(t *testing.T, tag string, personas map[string][]authz.Cell) (*rig, uuid.UUID) {
	t.Helper()
	ws := uid(tag)
	az, _ := realAuth(ws, personas)
	r := newRigAuth(t, az, ws)
	for p := range personas {
		if !strings.HasPrefix(p, "cust") {
			r.member(t, ws, p)
		}
	}
	return r, ws
}

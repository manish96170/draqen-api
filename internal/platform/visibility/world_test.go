package visibility

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

var orgB = nid(82)

func usr(n int) uuid.UUID { return nid(100 + n) }

func baseTeams() []team {
	return []team{{id: tm0}, {id: tm1, org: orgB}, {id: tm2, private: true, members: []uuid.UUID{usr(1), usr(2)}},
		{id: tm3, private: true, members: []uuid.UUID{usr(1)}}}
}

func roles() []authz.Role {
	own := []authz.Cond{{Op: "own_only"}}
	stat := []authz.Cond{{Op: "status_category_in", Values: []string{"started", "unstarted"}}}
	all := allowAtoms("workspace", uuid.Nil, nil, atoms...)
	return []authz.Role{
		{ID: rAll, MemberType: "internal", Cells: all},
		{ID: rRead, MemberType: "internal", Cells: allowAtoms("workspace", uuid.Nil, nil, "issue.read", "comment.read.external", "project.read", "customer.read")},
		{ID: rNone, MemberType: "internal"},
		{ID: rTeam, MemberType: "internal", Cells: allowAtoms("team", tm1, nil, "issue.read", "comment.read.external", "project.read")},
		{ID: rDenyLbl, MemberType: "internal", Cells: append(allowAtoms("workspace", uuid.Nil, nil, "issue.read", "comment.read.external"),
			authz.Cell{Atom: "issue.read", Effect: "deny", ScopeType: "label", ScopeID: lblX})},
		{ID: rOwn, MemberType: "internal", Cells: allowAtoms("workspace", uuid.Nil, own, "issue.read", "comment.read.external")},
		{ID: rStat, MemberType: "internal", Cells: allowAtoms("workspace", uuid.Nil, stat, "issue.read")},
		{ID: rCust, MemberType: "customer", Cells: allowAtoms("workspace", uuid.Nil, nil, "issue.read", "comment.read.external", "customer.read")},
		{ID: rGuest, MemberType: "guest", Cells: allowAtoms("workspace", uuid.Nil, nil, "issue.read", "comment.read.external")},
	}
}

type archetype struct {
	name  string
	n     int
	base  uuid.UUID
	mt    string
	org   uuid.UUID
	cust  uuid.UUID
	extra []authz.Assignment
}

func archetypes() []archetype {
	return []archetype{
		{name: "owner_member_of_all_teams", n: 1, base: rAll, mt: "internal"},
		{name: "admin_private_team_member", n: 2, base: rAll, mt: "internal"},
		{name: "developer", n: 3, base: rRead, mt: "internal"},
		{name: "team_scoped_cell", n: 4, base: rTeam, mt: "internal"},
		{name: "team_scoped_assignment", n: 5, base: rRead, mt: "internal", extra: []authz.Assignment{
			{ID: nid(700), RoleID: rAll, ScopeType: "team", ScopeID: tm0, Source: "direct"}}},
		{name: "label_deny", n: 6, base: rDenyLbl, mt: "internal"},
		{name: "own_only", n: 7, base: rOwn, mt: "internal"},
		{name: "status_category", n: 8, base: rStat, mt: "internal"},
		{name: "org_member", n: 9, base: rRead, mt: "internal", org: orgA},
		{name: "customer_org_mode", n: 10, base: rCust, mt: "customer", cust: cust1},
		{name: "guest", n: 11, base: rGuest, mt: "guest"},
		{name: "no_grant", n: 12, base: rNone, mt: "internal"},
	}
}

func newWorld(as []archetype) *world {
	w := &world{
		ws: &authz.WorkspaceSnapshot{WorkspaceID: wsID, RolesEpoch: epA.Roles, Status: "active", Roles: roles(),
			Teams: map[uuid.UUID]authz.TeamNode{tm1: {Ancestors: []uuid.UUID{tm0}, InheritAccess: true}}},
		actors: map[uuid.UUID]*authz.ActorSnapshot{}, epochs: map[uuid.UUID]reqctx.Epochs{},
	}
	for _, a := range as {
		w.actors[usr(a.n)] = &authz.ActorSnapshot{WorkspaceID: wsID, UserID: usr(a.n), Epochs: epA, Status: "active", UserStatus: "active",
			MemberType: a.mt, BaseRoleID: a.base, OrganizationID: a.org, CustomerID: a.cust, Assignments: a.extra}
		w.epochs[usr(a.n)] = epA
	}
	return w
}

func (a archetype) actor() reqctx.Actor {
	return reqctx.Actor{WorkspaceID: wsID, UserID: usr(a.n), MemberType: reqctx.MemberType(a.mt), ActorType: "user", ActorID: usr(a.n), CustomerID: a.cust, OrganizationID: a.org}
}

type fakeFilter struct{}

func (fakeFilter) Fragment(_ context.Context, _ db.Querier, _ uuid.UUID, al string) (sqlb.Fragment, error) {
	return frag(func(b *sqlb.Builder) string { return al + ".region = " + b.Arg("eu") }), nil
}

func fakeSrc(mode string) CustomerSource {
	return func(context.Context, db.Querier, uuid.UUID) (CustomerSettings, error) {
		return CustomerSettings{Mode: mode, HideLabelIDs: []uuid.UUID{lblX}}, nil
	}
}

type fakeL1b struct{ err error }

func (fakeL1b) Layer() Layer       { return L1bSecurity }
func (fakeL1b) Entities() []Entity { return []Entity{"issue", "comment"} }
func (f fakeL1b) Fragment(_ context.Context, _ db.Querier, r Request, _ *authz.ActorSnapshot) (sqlb.Fragment, Meta, error) {
	col := r.Alias + ".security_level_id IS NULL"
	if r.Entity == "comment" {
		col = r.Alias + ".issue_id IN (SELECT s.id FROM issues s WHERE s.security_level_id IS NULL)"
	}
	return lit(col), Meta{ViaOverrideColumn: "(" + r.Alias + ".security_level_id IS NOT NULL) AS via_override"}, f.err
}

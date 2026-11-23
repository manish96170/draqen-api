package authz_test

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

var (
	rOwner, rAdmin, rDev, rView, rLead, rNodel = id(10), id(11), id(12), id(13), id(14), id(15)
	rCust, rGuest, rSev, rQA, rDL, rView2      = id(16), id(17), id(18), id(19), id(20), id(21)
	tm0, tm1, tm2, tm3, tm9                    = id(30), id(31), id(32), id(33), id(39)
	prj1, prj2, cus1, cus9, lbl1               = id(41), id(42), id(51), id(59), id(61)
	st1, st2, grpX                             = id(71), id(72), id(81)
)

func allow(atoms ...string) []authz.Cell {
	var out []authz.Cell
	for _, a := range atoms {
		out = append(out, authz.Cell{Atom: a, Effect: "allow", ScopeType: "workspace"})
	}
	return out
}

func deny(atom, scope string, sid uuid.UUID) authz.Cell {
	return authz.Cell{Atom: atom, Effect: "deny", ScopeType: scope, ScopeID: sid}
}

func baseWorkspace() *authz.WorkspaceSnapshot {
	staff := []string{"issue.read", "issue.update", "issue.transition", "comment.create.external", "comment.read.internal"}
	admin := append(allow(staff...), allow("issue.delete", "role.manage", "rule.manage.team", "authz.explain.self", "authz.explain.any")...)
	owner := append(append([]authz.Cell{}, admin...), deny("role.manage", "workspace", uuid.Nil))
	cust := append(allow("issue.read", "comment.create.external"), authz.Cell{Atom: "issue.update", Effect: "allow", ScopeType: "workspace",
		Conds: []authz.Cond{{Op: "same_customer"}}})
	return &authz.WorkspaceSnapshot{WorkspaceID: wsID, RolesEpoch: epA.Roles, Status: "active",
		Roles: []authz.Role{
			{ID: rOwner, MemberType: "internal", Protected: true, Cells: owner},
			{ID: rAdmin, MemberType: "internal", Cells: admin},
			{ID: rDev, MemberType: "internal", Cells: allow(append(staff, "authz.explain.self")...)},
			{ID: rView, MemberType: "internal", Cells: allow("issue.read", "comment.read.internal")},
			{ID: rView2, MemberType: "internal", Cells: allow("issue.read")},
			{ID: rLead, MemberType: "internal", BaseID: rDev, Cells: allow("rule.manage.team")},
			{ID: rNodel, MemberType: "internal", BaseID: rDev, Cells: []authz.Cell{deny("issue.update", "workspace", uuid.Nil)}},
			{ID: rCust, MemberType: "customer", Cells: cust},
			{ID: rGuest, MemberType: "guest", Cells: allow("issue.read", "comment.create.external")},
			{ID: rSev, MemberType: "internal", Cells: allow("field.severity.edit")},
			{ID: rQA, MemberType: "internal", Cells: allow("issue.read", "issue.transition")},
			{ID: rDL, MemberType: "internal", Cells: []authz.Cell{deny("issue.read", "label", lbl1)}},
		},
		Teams: map[uuid.UUID]authz.TeamNode{tm1: {Ancestors: []uuid.UUID{tm0}}, tm3: {Ancestors: []uuid.UUID{tm0}, InheritAccess: true}},
		Edges: []authz.TransitionEdge{{From: st1, To: st2, Restricted: true, Subjects: []authz.Subject{
			{Kind: "role", ID: rQA, Effect: "allow"}, {Kind: "group", ID: grpX, Effect: "deny"}}}},
	}
}

func asg(role uuid.UUID, scope string, sid uuid.UUID) authz.Assignment {
	return authz.Assignment{ID: id(700), RoleID: role, ScopeType: scope, ScopeID: sid, Source: "direct"}
}

func actorSnap(user, base uuid.UUID, mt string) *authz.ActorSnapshot {
	return &authz.ActorSnapshot{WorkspaceID: wsID, UserID: user, Epochs: epA, Status: "active", UserStatus: "active", MemberType: mt,
		BaseRoleID: base, CustomerID: cus1}
}

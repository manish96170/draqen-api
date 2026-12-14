package acltest

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func e(from, to int, restricted bool, subs ...Subject) Edge {
	return Edge{From: from, To: to, Restricted: restricted, Subjects: subs}
}

func allow(kind, ref string) Subject { return Subject{Kind: kind, Ref: ref, Effect: "allow"} }

func deny(kind, ref string) Subject { return Subject{Kind: kind, Ref: ref, Effect: "deny"} }

// Cases is the contract (F06 3.4, RULE-9, RULE-10, RULE-18, RULE-13): effective = NOT(any matching deny) AND (open OR any matching allow); the
// exact edge wins when restricted, else the wildcard when restricted, else the open edge; no edge and no rows is open.
func Cases() []Case {
	return []Case{
		{Name: "no edge is open", User: UserDev, From: 0, To: 1, Want: true},
		{Name: "open edge without rows is open", Edges: []Edge{e(0, 1, false)}, User: UserDev, From: 0, To: 1, Want: true},
		{Name: "restricted, holder of an allowed role", Edges: []Edge{e(0, 1, true, allow("role", RoleQA))}, User: UserQA, From: 0, To: 1, Want: true},
		{Name: "restricted, role not held", Edges: []Edge{e(0, 1, true, allow("role", RoleQA))}, User: UserDev, From: 0, To: 1, Want: false},
		{Name: "restricted, allowed by group", Edges: []Edge{e(0, 1, true, allow("group", GroupOps))}, User: UserQA, From: 0, To: 1, Want: true},
		{Name: "restricted, group not held", Edges: []Edge{e(0, 1, true, allow("group", GroupOps))}, User: UserDev, From: 0, To: 1, Want: false},
		{Name: "restricted, allowed by member type", Edges: []Edge{e(0, 1, true, allow("member_type", "internal"))}, User: UserDev, From: 0, To: 1, Want: true},
		{Name: "restricted, member type differs", Edges: []Edge{e(0, 1, true, allow("member_type", "internal"))}, User: UserCustomer, From: 0, To: 1, Want: false},
		{Name: "deny beats allow", Edges: []Edge{e(0, 1, true, allow("role", RoleQA), deny("group", GroupOps))}, User: UserQA, From: 0, To: 1, Want: false},
		{Name: "deny on an open edge", Edges: []Edge{e(0, 1, false, deny("role", RoleDev))}, User: UserDev, From: 0, To: 1, Want: false},
		{Name: "deny of another role leaves an open edge open", Edges: []Edge{e(0, 1, false, deny("role", RoleDev))}, User: UserQA, From: 0, To: 1, Want: true},
		{Name: "customer member type denied", Edges: []Edge{e(0, 1, false, deny("member_type", "customer"))}, User: UserCustomer, From: 0, To: 1, Want: false},
		{Name: "restricted without allow rows denies", Edges: []Edge{e(0, 1, true)}, User: UserQA, From: 0, To: 1, Want: false},
		{Name: "exact restricted wins over open wildcard", Edges: []Edge{e(0, 1, true, allow("role", RoleQA)), e(-1, 1, false)}, User: UserDev, From: 0, To: 1, Want: false},
		{Name: "open exact, restricted wildcard applies", Edges: []Edge{e(0, 1, false), e(-1, 1, true, allow("role", RoleQA))}, User: UserDev, From: 0, To: 1, Want: false},
		{Name: "restricted wildcard allows holder", Edges: []Edge{e(-1, 1, true, allow("role", RoleQA))}, User: UserQA, From: 2, To: 1, Want: true},
		{Name: "wildcard does not apply to another target", Edges: []Edge{e(-1, 2, true, allow("role", RoleQA))}, User: UserDev, From: 0, To: 1, Want: true},
		{Name: "exact edge of another source does not apply", Edges: []Edge{e(2, 1, true, allow("role", RoleQA))}, User: UserDev, From: 0, To: 1, Want: true},
		{Name: "create uses the wildcard edge only", Edges: []Edge{e(0, 1, true, allow("role", RoleQA)), e(-1, 1, true, allow("role", RoleDev))}, User: UserDev, From: -1, To: 1, Want: true},
		{Name: "create is denied by the wildcard edge", Edges: []Edge{e(-1, 1, true, allow("role", RoleQA))}, User: UserDev, From: -1, To: 1, Want: false},
		{Name: "a role of another team, revoked or expired does not allow", Edges: []Edge{e(0, 1, true, allow("role", RoleQA))}, User: UserDev, From: 0, To: 1, Decoys: []string{RoleQA}, Want: false},
		{Name: "a decoy role does not trigger a deny", Edges: []Edge{e(0, 1, false, deny("role", RoleQA))}, User: UserDev, From: 0, To: 1, Decoys: []string{RoleQA}, Want: true},
		{Name: "inherited allow", Edges: []Edge{e(0, 1, true, allow("role", RoleQA))}, User: UserDev, From: 0, To: 1, Inherited: []string{RoleQA}, Want: true},
		{Name: "inherited allow ignored without team.inherit.access", Edges: []Edge{e(0, 1, true, allow("role", RoleQA))}, User: UserDev, From: 0, To: 1, Inherited: []string{RoleQA}, NoInherit: true, Want: false},
		{Name: "inherited deny on an open edge", Edges: []Edge{e(0, 1, false, deny("role", RoleQA))}, User: UserDev, From: 0, To: 1, Inherited: []string{RoleQA}, Want: false},
		{Name: "inherited deny ignored without team.inherit.access", Edges: []Edge{e(0, 1, false, deny("role", RoleQA))}, User: UserDev, From: 0, To: 1, Inherited: []string{RoleQA}, NoInherit: true, Want: true},
		{Name: "inherited deny beats an own allow", Edges: []Edge{e(0, 1, true, allow("role", RoleDev), deny("role", RoleQA))}, User: UserDev, From: 0, To: 1, Inherited: []string{RoleQA}, Want: false},
		{Name: "a member with no matching holding", Edges: []Edge{e(0, 1, true, allow("role", RoleQA))}, User: UserNobody, From: 0, To: 1, Want: false},
		{Name: "a user who is not an active member holds nothing", Edges: []Edge{e(0, 1, true, allow("member_type", "internal"))}, User: UserGone, From: 0, To: 1, Want: false},
		{Name: "a user who is not an active member passes an open edge", Edges: []Edge{e(0, 1, false)}, User: UserGone, From: 0, To: 1, Want: true},
	}
}

// Run executes every case against the factory's reader.
func Run(t *testing.T, f Factory) {
	t.Helper()
	for _, c := range Cases() {
		t.Run(c.Name, func(t *testing.T) {
			in := f(t, c)
			var from *uuid.UUID
			if c.From >= 0 {
				from = &in.Statuses[c.From]
			}
			var got bool
			call := func(ctx context.Context, q db.Querier) (err error) {
				got, err = in.Reader.TransitionAllowed(ctx, q, in.Actor, in.Team, in.Workflow, from, in.Statuses[c.To])
				return err
			}
			var err error
			if in.Within != nil {
				err = in.Within(call)
			} else {
				err = call(context.Background(), in.Q)
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != c.Want {
				t.Fatalf("TransitionAllowed = %v, want %v", got, c.Want)
			}
		})
	}
}

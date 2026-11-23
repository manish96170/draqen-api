package authz_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func guestWorld(level string, extra ...authz.Cell) (*world, reqctx.Actor) {
	w, act, _, _ := buildCase(persona{base: rGuest, mt: "guest"})
	w.ws.Roles = append(w.ws.Roles, authz.Role{ID: id(320), MemberType: "guest", Cells: append(allow("issue.read", "comment.create.external"), extra...)})
	a := asg(id(320), "workspace", uuid.Nil)
	a.AccessLevel = level
	w.actors[user].BaseRoleID = uuid.Nil
	w.actors[user].Assignments = []authz.Assignment{a}
	return w, act
}

func TestAccessLevelClamp(t *testing.T) {
	for _, c := range []struct {
		level string
		want  map[string]bool
	}{
		{"", map[string]bool{"issue.read": true, "comment.create.external": true}},
		{"full", map[string]bool{"issue.read": true, "comment.create.external": true}},
		{"read", map[string]bool{"issue.read": true, "comment.create.external": false}},
		{"comment", map[string]bool{"issue.read": true, "comment.create.external": true}},
		{"bogus", map[string]bool{"issue.read": false, "comment.create.external": false}},
	} {
		w, act := guestWorld(c.level)
		e := newEngine(t, w, clock.Fake(t0), nil)
		for atom, want := range c.want {
			d, err := e.Can(txCtx(user, epA), act, atom, authz.Scope{})
			if err != nil || d.Allow != want {
				t.Errorf("level %q %s: %+v %v", c.level, atom, d, err)
			}
		}
	}
}

func TestClampNeverLiftsADeny(t *testing.T) {
	w, act := guestWorld("read", authz.Cell{Atom: "issue.read", Effect: "deny", ScopeType: "workspace"})
	e := newEngine(t, w, clock.Fake(t0), nil)
	if d, _ := e.Can(txCtx(user, epA), act, "issue.read", authz.Scope{}); d.Allow || d.Reason != "explicit_deny" {
		t.Fatalf("%+v", d)
	}
}

func TestBaseChainCycleDepthAndOrphans(t *testing.T) {
	w, act := devWorld()
	a, b, c, d, e5 := id(330), id(331), id(332), id(333), id(334)
	w.ws.Roles = append(w.ws.Roles,
		authz.Role{ID: a, MemberType: "internal", BaseID: b, Cells: allow("issue.read")},
		authz.Role{ID: b, MemberType: "internal", BaseID: a, Cells: allow("issue.delete")},
		authz.Role{ID: c, MemberType: "internal", BaseID: d, Cells: []authz.Cell{{Atom: "comment.read.internal", Effect: "allow", ScopeType: "workspace", OrphanedAt: &t0}}},
		authz.Role{ID: d, MemberType: "internal", BaseID: e5, Cells: nil},
		authz.Role{ID: e5, MemberType: "internal", BaseID: id(335), Cells: nil},
		authz.Role{ID: id(335), MemberType: "internal", BaseID: id(336), Cells: allow("issue.transition")},
		authz.Role{ID: id(336), MemberType: "internal", Cells: allow("issue.update")})
	w.actors[user].BaseRoleID = a
	w.actors[user].Assignments = []authz.Assignment{asg(c, "workspace", uuid.Nil)}
	eng := newEngine(t, w, clock.Fake(t0), nil)
	for atom, want := range map[string]bool{"issue.read": true, "issue.delete": true, "issue.transition": true, "issue.update": false, "comment.read.internal": false} {
		if d, err := eng.Can(txCtx(user, epA), act, atom, authz.Scope{}); err != nil || d.Allow != want {
			t.Errorf("%s: %+v %v", atom, d, err)
		}
	}
}

func TestWildcardFieldCellsAndClosure(t *testing.T) {
	w, act := devWorld()
	w.ws.Roles = append(w.ws.Roles,
		authz.Role{ID: id(340), MemberType: "internal", Cells: allow("field.*.edit")},
		authz.Role{ID: id(341), MemberType: "internal", Cells: []authz.Cell{{Atom: "field.*.view", Effect: "deny", ScopeType: "workspace"}}},
		authz.Role{ID: id(342), MemberType: "internal", Cells: allow("field.other.view")})
	w.actors[user].Assignments = []authz.Assignment{asg(id(340), "workspace", uuid.Nil)}
	e := newEngine(t, w, clock.Fake(t0), nil)
	chk := func(atom string, want bool, reason string) {
		t.Helper()
		if d, _ := e.Can(txCtx(user, epA), act, atom, authz.Scope{}); d.Allow != want || d.Reason != reason {
			t.Errorf("%s: %+v", atom, d)
		}
	}
	chk("field.title.edit", true, "ok")
	chk("field.*.edit", true, "ok")
	chk("field.severity.edit", true, "ok")
	chk("field.other.view", false, "no_grant") // role 342 closes it; only holders of an allow pass
	w.actors[user].Assignments = append(w.actors[user].Assignments, asg(id(341), "workspace", uuid.Nil))
	e.InvalidateActor(wsID, user)
	chk("field.title.view", false, "explicit_deny")
}

func TestTransitionEdgeSpecificityAndModes(t *testing.T) {
	w, act := devWorld()
	s3 := id(73)
	w.ws.Edges = []authz.TransitionEdge{
		{From: uuid.Nil, To: s3, Restricted: true},
		{From: st1, To: s3, Restricted: false},
		{From: st2, To: uuid.Nil, Restricted: false, Subjects: []authz.Subject{{Kind: "member_type", Value: "internal", Effect: "deny"}}},
	}
	e := newEngine(t, w, clock.Fake(t0), nil)
	chk := func(from, to uuid.UUID, want bool) {
		t.Helper()
		atom := "workflow.transition." + from.String() + "." + to.String()
		if d, _ := e.Can(txCtx(user, epA), act, atom, authz.Scope{}); d.Allow != want {
			t.Errorf("%s: %+v", atom, d)
		}
	}
	chk(st1, s3, true)  // exact edge wins over (any, s3) which is restricted
	chk(st2, s3, false) // (any, s3) restricted, no allow subject
	chk(st2, st1, false)
	chk(st1, st2, true) // no edge at all: everyone
	w.ws.Edges = nil
	e.Invalidate(wsID)
	chk(st1, st2, true)
}

func TestExpiredAssignmentBoundaryAndCustomerMembership(t *testing.T) {
	w, act := devWorld()
	edge := t0
	w.ws.Roles = append(w.ws.Roles, authz.Role{ID: id(350), MemberType: "internal", Cells: allow("issue.delete")})
	a := asg(id(350), "customer", cus1)
	a.ExpiresAt = &edge
	w.actors[user].Assignments = []authz.Assignment{a}
	clk := clock.Fake(t0.Add(-time.Second))
	e := newEngine(t, w, clk, nil)
	res := authz.Scope{} // no customer on the resource: the actor's own customer membership matches the scope
	if d, _ := e.Can(txCtx(user, epA), act, "issue.delete", res); !d.Allow {
		t.Fatalf("customer scope must match the actor's own customer: %+v", d)
	}
	clk.Set(t0)
	if d, _ := e.Can(txCtx(user, epA), act, "issue.delete", res); d.Allow {
		t.Fatal("an assignment expiring now is expired (checked at use)")
	}
}

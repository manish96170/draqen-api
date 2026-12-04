package authz_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func planOf(t *testing.T, w *world, act reqctx.Actor, atom string) authz.Plan {
	t.Helper()
	e := newEngine(t, w, clock.Fake(t0), nil)
	p, err := e.Plan(txCtx(user, epA), act, atom)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTrivialPlans(t *testing.T) {
	for _, c := range []struct {
		name        string
		p           persona
		atom        string
		allow, deny bool
		clauses     int
	}{
		{"owner", persona{base: rOwner, mt: "internal"}, "issue.read", true, false, 1},
		{"developer without grant", persona{base: rDev, mt: "internal"}, "issue.delete", false, true, 0},
		{"suspended", persona{base: rOwner, mt: "internal", mod: func(s *authz.ActorSnapshot, _ *reqctx.Actor, _ *env) { s.UserStatus = "x" }}, "issue.read", false, true, 0},
		{"baseline atom", persona{base: rView, mt: "internal"}, "me.drafts.manage", true, false, 1},
		{"setting gated atom", persona{base: rLead, mt: "internal"}, "rule.manage.team", false, true, 0},
		{"customer ceiling", persona{base: rCust, mt: "customer"}, "issue.delete", false, true, 0},
		{"label deny", persona{base: rView, mt: "internal", mod: func(s *authz.ActorSnapshot, _ *reqctx.Actor, _ *env) {
			more(s, asg(rDL, "workspace", uuid.Nil))
		}}, "issue.read", false, false, 2},
	} {
		w, act, _, _ := buildCase(c.p)
		p := planOf(t, w, act, c.atom)
		if a, d := p.Trivial(); a != c.allow || d != c.deny || p.Clauses() != c.clauses {
			t.Errorf("%s: trivial=(%v,%v) clauses=%d, terms=%+v", c.name, a, d, p.Clauses(), p.Terms())
		}
	}
}

func TestTermsShape(t *testing.T) {
	w, act, _, _ := buildCase(persona{base: rDev, mt: "internal", mod: func(s *authz.ActorSnapshot, _ *reqctx.Actor, _ *env) {
		s.BaseRoleID = id(310)
	}})
	w.ws.Roles = append(w.ws.Roles, authz.Role{ID: id(310), MemberType: "internal", Cells: []authz.Cell{{Atom: "issue.read", Effect: "allow",
		ScopeType: "team", ScopeID: tm0, Conds: []authz.Cond{{Op: "own_only"}, {Op: "status_category_in", Values: []string{"started"}}}}}})
	w.ws.Teams[tm3] = authz.TeamNode{Ancestors: []uuid.UUID{tm0}, InheritAccess: true}
	p := planOf(t, w, act, "issue.read")
	terms := p.Terms()
	if p.Clauses() != 2 || len(terms) != 6 {
		t.Fatalf("own_only doubles the group: clauses=%d terms=%+v", p.Clauses(), terms)
	}
	g1 := terms[:3]
	if g1[0].Kind != authz.TermIn || g1[0].Col != authz.ColTeam || !slices.Equal(g1[0].IDs, []uuid.UUID{tm0, tm3}) || g1[0].Negated ||
		g1[1].Kind != authz.TermIs || g1[1].Col != authz.ColCreatedBy || g1[2].Col != authz.ColStatusCat || g1[2].Strs[0] != "started" {
		t.Fatalf("group 1: %+v", g1)
	}
	if terms[4].Col != authz.ColAssignee || terms[4].Group == g1[0].Group {
		t.Fatalf("group 2: %+v", terms[3:])
	}
}

func TestTermsAreCopiesAndKindsAreClosed(t *testing.T) {
	w, act := devWorld()
	p := planOf(t, w, act, "issue.read")
	ts := p.Terms()
	ts[0].Kind, ts[0].IDs = authz.TermNone, append(ts[0].IDs, uuid.New())
	if all, _ := p.Trivial(); !all || p.Terms()[0].Kind != authz.TermAll {
		t.Fatal("mutating the returned terms changed the plan")
	}
	kinds := []authz.TermKind{authz.TermIn, authz.TermIs, authz.TermAll, authz.TermNone}
	for i, want := range []string{"in", "is", "all", "none"} {
		if string(kinds[i]) != want {
			t.Fatalf("kind %q", kinds[i])
		}
	}
	cols := []authz.LogicalCol{authz.ColTeam, authz.ColProject, authz.ColCustomer, authz.ColCreatedBy, authz.ColAssignee, authz.ColVisibility, authz.ColSecurityLevel}
	for i, want := range []string{"team_id", "project_id", "customer_id", "created_by_id", "assignee", "visibility", "security_level_id"} {
		if string(cols[i]) != want {
			t.Fatalf("column %q (data-model 01 4.3)", cols[i])
		}
	}
}

func TestPlanMemoIsPerCredentialAndPair(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	ctx := txCtx(user, epA)
	p1, _ := e.Plan(ctx, act, "issue.read")
	p2, _ := e.Plan(ctx, act, "issue.read")
	if w.acLoads != 1 || len(p1.Terms()) != len(p2.Terms()) {
		t.Fatalf("plan not memoised: %d actor loads", w.acLoads)
	}
	key := act
	key.ActorType, key.Credential = "api_key", reqctx.Credential{Kind: "api_key", Scopes: []string{"read"}, TeamRestriction: []uuid.UUID{tm9}}
	pk, _ := e.Plan(ctx, key, "issue.read")
	ts := pk.Terms()
	if a, _ := pk.Trivial(); a || !slices.ContainsFunc(ts, func(x authz.Term) bool { return x.Col == authz.ColTeam && slices.Contains(x.IDs, tm9) }) {
		t.Fatalf("a restricted key must not share the session plan: %+v", ts)
	}
	again, _ := e.Plan(ctx, act, "issue.read")
	if a, _ := again.Trivial(); !a {
		t.Fatal("session plan changed after the key plan")
	}
	w.actors[user].Epochs = reqctx.Epochs{Roles: 5, Subject: 8}
	w.actors[user].BaseRoleID = rView2
	_, _ = e.Plan(txCtx(user, reqctx.Epochs{Roles: 5, Subject: 8}), act, "issue.update")
	p3, _ := e.Plan(txCtx(user, reqctx.Epochs{Roles: 5, Subject: 8}), act, "issue.update")
	if _, d := p3.Trivial(); !d {
		t.Fatal("new pair must compile a new plan")
	}
}

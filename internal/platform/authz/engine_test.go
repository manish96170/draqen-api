package authz_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func devWorld() (*world, reqctx.Actor) {
	w, act, _, _ := buildCase(persona{base: rDev, mt: "internal"})
	return w, act
}

func TestOutsideTransactionFailsClosed(t *testing.T) {
	w, act := devWorld()
	eng := newEngine(t, w, clock.Fake(t0), nil)
	for _, f := range []func() error{
		func() error { _, err := eng.Can(context.Background(), act, "issue.read", authz.Scope{}); return err },
		func() error { _, err := eng.Plan(context.Background(), act, "issue.read"); return err },
		func() error { return eng.Require(context.Background(), act, "issue.read", authz.Scope{}, false) },
	} {
		if err := f(); !errors.Is(err, authz.ErrNoTxContext) {
			t.Fatalf("got %v, want ErrNoTxContext", err)
		}
	}
	sys := reqctx.Actor{WorkspaceID: wsID, MemberType: "internal", ActorType: "system"}
	if d, err := eng.Can(context.Background(), sys, "issue.read", authz.Scope{}); err != nil || !d.Allow {
		t.Fatalf("system actor outside a transaction: %+v %v", d, err)
	}
	if w.wsLoads+w.acLoads != 0 {
		t.Fatal("nothing may be loaded without a transaction")
	}
}

func TestForeignWorkspaceIsRefused(t *testing.T) {
	w, act := devWorld()
	eng := newEngine(t, w, clock.Fake(t0), nil)
	act.WorkspaceID = id(2)
	if _, err := eng.Can(txCtx(user, epA), act, "issue.read", authz.Scope{}); !errors.Is(err, authz.ErrForeignWorkspace) {
		t.Fatalf("got %v", err)
	}
	sys := reqctx.Actor{WorkspaceID: id(2), MemberType: "internal", ActorType: "system"}
	if d, _ := eng.Can(txCtx(user, epA), sys, "issue.read", authz.Scope{}); d.Allow {
		t.Fatal("a system actor of another workspace must not pass inside this transaction")
	}
	if d, _ := eng.Can(context.Background(), reqctx.Actor{ActorType: "system", MemberType: "internal"}, "issue.read", authz.Scope{}); d.Allow {
		t.Fatal("a system actor without workspace must not pass")
	}
}

func TestNotConfiguredAndBadSnapshots(t *testing.T) {
	w, act := devWorld()
	bad := authz.New(authz.Deps{Snapshots: w})
	if _, err := bad.Can(txCtx(user, epA), act, "issue.read", authz.Scope{}); !errors.Is(err, authz.ErrNotConfigured) {
		t.Fatalf("got %v", err)
	}
	w.actors[user].UserID = id(5)
	eng := newEngine(t, w, clock.Fake(t0), nil)
	if _, err := eng.Can(txCtx(user, epA), act, "issue.read", authz.Scope{}); !errors.Is(err, authz.ErrBadSnapshot) {
		t.Fatalf("foreign member snapshot: %v", err)
	}
	w.actors[user] = nil
	if _, err := eng.Can(txCtx(user, epA), act, "issue.read", authz.Scope{}); !errors.Is(err, authz.ErrBadSnapshot) {
		t.Fatalf("nil snapshot: %v", err)
	}
	w.actors[user] = actorSnap(user, rDev, "")
	if _, err := eng.Can(txCtx(user, epA), act, "issue.read", authz.Scope{}); !errors.Is(err, authz.ErrBadSnapshot) {
		t.Fatalf("snapshot without member type: %v", err)
	}
}

func TestUnknownAndMalformedAtomsDeny(t *testing.T) {
	w, act := devWorld()
	eng := newEngine(t, w, clock.Fake(t0), nil)
	bad := []string{"", "no.such.atom", "ISSUE.READ", "issue..read", "field.Bad Key.view", "field.x.delete", "workflow.transition.a.b",
		"workflow.transition." + st1.String(), "workflow.transition.*.*.*", "issue.read; drop", "authz.explain"}
	for _, a := range bad {
		d, err := eng.Can(txCtx(user, epA), act, a, authz.Scope{})
		if err != nil || d.Allow || d.Reason != "no_grant" {
			t.Errorf("%q: %+v %v", a, d, err)
		}
		if p, _ := eng.Plan(txCtx(user, epA), act, a); p != nil {
			if all, deny := p.Trivial(); all || !deny {
				t.Errorf("plan of %q is not deny-all", a)
			}
		}
	}
	if _, err := eng.Plan(txCtx(user, epA), act, "field.severity.view"); !errors.Is(err, authz.ErrNotPlannable) {
		t.Fatalf("dynamic atom plan: %v", err)
	}
}

func TestUnknownConditionOpAllowFalseDenyTrue(t *testing.T) {
	w, act := devWorld()
	ws := w.ws
	ws.Roles = append(ws.Roles, authz.Role{ID: id(300), MemberType: "internal", Cells: []authz.Cell{
		{Atom: "issue.delete", Effect: "allow", ScopeType: "workspace", Conds: []authz.Cond{{Op: "bogus"}}},
		{Atom: "issue.update", Effect: "deny", ScopeType: "workspace", Conds: []authz.Cond{{Op: "bogus"}}}}})
	w.actors[user].Assignments = []authz.Assignment{asg(id(300), "workspace", uuid.Nil)}
	eng := newEngine(t, w, clock.Fake(t0), nil)
	if d, _ := eng.Can(txCtx(user, epA), act, "issue.delete", authz.Scope{}); d.Allow {
		t.Fatal("allow with an unknown condition op must not match")
	}
	if d, _ := eng.Can(txCtx(user, epA), act, "issue.update", authz.Scope{}); d.Allow || d.Reason != "explicit_deny" {
		t.Fatalf("deny with an unknown condition op must apply: %+v", d)
	}
}

func TestClosedListsMatchSpec(t *testing.T) {
	reasons := []string{"ok", "user_suspended", "entitlement_required", "member_type_ceiling", "credential_scope", "explicit_deny", "no_grant",
		"setting_disabled", "workspace_inactive", "view_as_write_blocked"}
	if len(authz.Reasons) != len(reasons) {
		t.Fatalf("reasons %v", authz.Reasons)
	}
	for i := range reasons {
		if authz.Reasons[i] != reasons[i] {
			t.Fatalf("reason %d: %q", i, authz.Reasons[i])
		}
	}
	seen := map[string]bool{}
	for _, r := range reasonOf {
		seen[r] = true
	}
	for _, r := range authz.Reasons {
		if !seen[r] {
			t.Errorf("reason %q is never produced by the decision table", r)
		}
	}
	if len(authz.Steps) != 12 {
		t.Fatalf("steps %v: 01 4.2 has steps 1, 2, 2b, 3, 4, 5, 6, 7, 8, 9, 10, 11", authz.Steps)
	}
}

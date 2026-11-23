package authz_test

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"testing"
)

func TestReviewTransitionAllowBypassesACL(t *testing.T) {
	w, a, res, _ := buildCase(persona{name: "viewer", base: rView, mt: "internal"})
	atom := "workflow.transition." + st1.String() + "." + st2.String()
	w.ws.Roles = append(w.ws.Roles, authz.Role{ID: id(350), MemberType: "internal", Cells: []authz.Cell{{Atom: atom, Effect: "allow", ScopeType: "workspace"}}})
	w.actors[user].Assignments = []authz.Assignment{asg(id(350), "workspace", uuid.Nil)}
	w.actors[user].GroupIDs = []uuid.UUID{grpX}
	e := newEngine(t, w, clock.Fake(t0), nil)
	d, err := e.Can(txCtx(user, epA), a, atom, res)
	if err != nil {
		t.Fatal(err)
	}
	if d.Allow {
		t.Fatal("role cell allows transition despite ACL group deny and missing coarse transition grant")
	}
}

func TestReviewInstanceRealmNotEnforced(t *testing.T) {
	w, a, res, _ := buildCase(persona{name: "viewer", base: rView, mt: "internal"})
	a.IsInstanceAdmin = true
	e := newEngine(t, w, clock.Fake(t0), nil)
	d, err := e.Can(txCtx(user, epA), a, "instance.audit.read", res)
	if err != nil {
		t.Fatal(err)
	}
	if d.Allow {
		t.Fatal("workspace actor was admitted to instance atom by boolean flag")
	}
}

func TestReviewEntitlementRevocationPlan(t *testing.T) {
	w, a, res, _ := buildCase(persona{name: "admin", base: rAdmin, mt: "internal"})
	e := newEngine(t, w, clock.Fake(t0), nil)
	ctx := txCtx(user, epA)
	if _, err := e.Plan(ctx, a, "role.manage"); err != nil {
		t.Fatal(err)
	}
	w.entOff["custom_roles"] = true
	p, err := e.Plan(ctx, a, "role.manage")
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.Can(ctx, a, "role.manage", res)
	if err != nil {
		t.Fatal(err)
	}
	_, deny := p.Trivial()
	if !deny && !d.Allow {
		t.Fatal("revoked entitlement: plan permits while Can denies")
	}
}

func TestReviewOutsideTxBoundary(t *testing.T) {
	w, a, res, _ := buildCase(persona{name: "dev", base: rDev, mt: "internal"})
	e := newEngine(t, w, clock.Fake(t0), nil)
	for _, atom := range []string{"no.such.atom", "field.severity.view", "issue.read"} {
		if _, err := e.Can(context.Background(), a, atom, res); !errors.Is(err, authz.ErrNoTxContext) {
			t.Fatalf("Can %s outside tx: %v", atom, err)
		}
		if _, err := e.Plan(context.Background(), a, atom); !errors.Is(err, authz.ErrNoTxContext) {
			t.Fatalf("Plan %s outside tx: %v", atom, err)
		}
	}
}

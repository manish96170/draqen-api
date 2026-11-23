package authz_test

import (
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"testing"
	"time"
)

func TestReviewExpiredElevationPlan(t *testing.T) {
	w, a, res, _ := buildCase(persona{name: "dev", base: rDev, mt: "internal"})
	exp := t0.Add(time.Second)
	x := asg(rAdmin, "workspace", uuid.Nil)
	x.ExpiresAt = &exp
	w.actors[user].Assignments = []authz.Assignment{x}
	c := clock.Fake(t0)
	e := newEngine(t, w, c, nil)
	ctx := txCtx(user, epA)
	if _, err := e.Plan(ctx, a, "issue.delete"); err != nil {
		t.Fatal(err)
	}
	c.Advance(2 * time.Second)
	p, err := e.Plan(ctx, a, "issue.delete")
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.Can(ctx, a, "issue.delete", res)
	if err != nil {
		t.Fatal(err)
	}
	_, deny := p.Trivial()
	if !deny && !d.Allow {
		t.Fatalf("expired elevation: cached plan permits while Can denies: %+v", p.Terms())
	}
}

func TestReviewViewAsAdminRevokePlan(t *testing.T) {
	w, a, res, _ := buildCase(persona{name: "dev", base: rDev, mt: "internal", mod: viewAs(id(801))})
	e := newEngine(t, w, clock.Fake(t0), nil)
	ctx := txCtx(user, epA)
	if _, err := e.Plan(ctx, a, "issue.read"); err != nil {
		t.Fatal(err)
	}
	ep2 := reqctx.Epochs{Roles: epA.Roles, Subject: epA.Subject + 1}
	w.epochs[id(801)] = ep2
	s := *w.actors[id(801)]
	s.Epochs = ep2
	s.BaseRoleID = uuid.Nil
	w.actors[id(801)] = &s
	e.InvalidateActor(wsID, id(801))
	p, err := e.Plan(ctx, a, "issue.read")
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.Can(ctx, a, "issue.read", res)
	if err != nil {
		t.Fatal(err)
	}
	_, deny := p.Trivial()
	if !deny && !d.Allow {
		t.Fatalf("admin revoked: cached plan permits while Can denies: %+v", p.Terms())
	}
}

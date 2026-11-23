package authz_test

import (
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"testing"
)

func TestReviewBaselineTeamRestriction(t *testing.T) {
	w, a, res, _ := buildCase(persona{name: "dev", base: rDev, mt: "internal"})
	a.ActorType = "api_key"
	a.Credential = reqctx.Credential{Kind: "api_key", Scopes: []string{"admin"}, TeamRestriction: []uuid.UUID{tm2}}
	e := newEngine(t, w, clock.Fake(t0), nil)
	ctx := txCtx(user, epA)
	p, err := e.Plan(ctx, a, "me.drafts.manage")
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.Can(ctx, a, "me.drafts.manage", res)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := p.Trivial()
	if all && !d.Allow {
		t.Fatal("baseline plan ignores key team restriction")
	}
}

func TestReviewPlainRegistrySecurityMetadata(t *testing.T) {
	w, a, res, _ := buildCase(persona{name: "admin", base: rAdmin, mt: "internal"})
	w.entOff["custom_roles"] = true
	e := newEngine(t, w, clock.Fake(t0), func(d *authz.Deps) { d.Registry = testkit.AtomRegistry{"role.manage": true} })
	got, err := e.Can(txCtx(user, epA), a, "role.manage", res)
	if err != nil {
		t.Fatal(err)
	}
	if got.Allow {
		t.Fatal("plain Registry dropped entitlement metadata and allowed role.manage")
	}
}

type nilRenderer struct{}

func (nilRenderer) NotFound() error                         { return nil }
func (nilRenderer) Forbidden(authz.Decision) error          { return nil }
func (nilRenderer) ForbiddenExplained(authz.Decision) error { return nil }
func (nilRenderer) EntitlementRequired(string) error        { return nil }
func (nilRenderer) SettingDisabled(string) error            { return nil }
func TestReviewRequireRendererNil(t *testing.T) {
	w, a, res, _ := buildCase(persona{name: "viewer", base: rView, mt: "internal"})
	e := newEngine(t, w, clock.Fake(t0), func(d *authz.Deps) { d.Errors = nilRenderer{} })
	if err := e.Require(txCtx(user, epA), a, "issue.update", res, false); err == nil {
		t.Fatal("renderer nil converted deny to successful Require")
	}
}

func TestReviewUnknownAssignmentScope(t *testing.T) {
	w, a, res, _ := buildCase(persona{name: "viewer", base: uuid.Nil, mt: "internal"})
	w.actors[user].Assignments = []authz.Assignment{asg(rView, "typo", uuid.Nil)}
	e := newEngine(t, w, clock.Fake(t0), nil)
	ctx := txCtx(user, epA)
	p, err := e.Plan(ctx, a, "issue.read")
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.Can(ctx, a, "issue.read", res)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := p.Trivial()
	if all && !d.Allow {
		t.Fatal("unknown assignment scope: plan allows all, Can denies")
	}
}

func TestReviewMissingCustomerDenyCondition(t *testing.T) {
	w, a, res, _ := buildCase(persona{name: "viewer", base: rView, mt: "internal"})
	w.actors[user].CustomerID = uuid.Nil
	res.CustomerID = uuid.Nil
	w.ws.Roles = append(w.ws.Roles, authz.Role{ID: id(350), MemberType: "internal", Cells: []authz.Cell{{Atom: "issue.read", Effect: "deny", ScopeType: "workspace", Conds: []authz.Cond{{Op: "same_customer"}}}}})
	w.actors[user].Assignments = []authz.Assignment{asg(id(350), "workspace", uuid.Nil)}
	e := newEngine(t, w, clock.Fake(t0), nil)
	ctx := txCtx(user, epA)
	p, err := e.Plan(ctx, a, "issue.read")
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.Can(ctx, a, "issue.read", res)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := p.Trivial()
	if all && !d.Allow {
		t.Fatal("missing customer: plan discarded deny condition, Can denies")
	}
}

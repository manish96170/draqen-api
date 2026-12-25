package visibility

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

func TestRefusals(t *testing.T) {
	w := newWorld(archetypes())
	clk := clock.Fake(t0)
	full := func(extra ...LayerProvider) []LayerProvider {
		return append([]LayerProvider{NewL1Teams(w, nil), NewL1cOrg(nil), NewL2MemberType(nil, fakeFilter{}, fakeSrc("org")), NewL3Permission(nil)}, extra...)
	}
	dev, cust := arche("developer"), arche("customer_org_mode")
	for name, tc := range map[string]struct {
		c   Composer
		a   archetype
		mod func(*Request)
		ctx func(*fakeQ) context.Context
		err error
	}{
		"missing L1b for an issue":   {NewComposerWith(authzOf(t, w, clk), Options{}, full()...), dev, nil, nil, ErrLayerMissing},
		"nil authorizer":             {NewComposer(nil, full(fakeL1b{})...), dev, nil, nil, ErrBadDeps},
		"nil provider":               {NewComposer(authzOf(t, w, clk), nil), dev, nil, nil, ErrBadDeps},
		"unknown layer":              {NewComposer(authzOf(t, w, clk), layerX{}), dev, nil, nil, ErrBadDeps},
		"no snapshot loader":         {NewComposer(authzOf(t, w, clk), NewL3Permission(nil)), dev, nil, nil, ErrNoSnapshots},
		"layer error":                {NewComposerWith(authzOf(t, w, clk), Options{}, full(fakeL1b{err: errBoom})...), dev, nil, nil, errBoom},
		"customer without a filter":  {NewComposerWith(authzOf(t, w, clk), Options{}, append(full(fakeL1b{})[:2:2], NewL2MemberType(nil, nil, nil), NewL3Permission(nil), fakeL1b{})...), cust, nil, nil, ErrLayerMissing},
		"system actor":               {NewComposerWith(authzOf(t, w, clk), Options{}, full(fakeL1b{})...), dev, func(r *Request) { r.Actor = reqctx.Actor{WorkspaceID: wsID, ActorType: "system"} }, nil, ErrSystemActor},
		"no transaction":             {NewComposerWith(authzOf(t, w, clk), Options{}, full(fakeL1b{})...), dev, nil, func(*fakeQ) context.Context { return context.Background() }, ErrNoTx},
		"foreign workspace":          {NewComposerWith(authzOf(t, w, clk), Options{}, full(fakeL1b{})...), dev, func(r *Request) { r.Actor.WorkspaceID = nid(2) }, nil, ErrInvalidRequest},
		"alias injection":            {NewComposerWith(authzOf(t, w, clk), Options{}, full(fakeL1b{})...), dev, func(r *Request) { r.Alias = "i; DROP TABLE issues" }, nil, ErrInvalidRequest},
		"unknown entity":             {NewComposerWith(authzOf(t, w, clk), Options{}, full(fakeL1b{})...), dev, func(r *Request) { r.Entity = "secret" }, nil, ErrInvalidRequest},
		"atom of another entity":     {NewComposerWith(authzOf(t, w, clk), Options{}, full(fakeL1b{})...), dev, func(r *Request) { r.Atom = "project.read" }, nil, ErrInvalidRequest},
		"admin console on issues":    {NewComposerWith(authzOf(t, w, clk), Options{}, full(fakeL1b{})...), dev, func(r *Request) { r.AdminConsole = true }, nil, ErrInvalidRequest},
		"pin on an entity w/o teams": {NewComposerWith(authzOf(t, w, clk), Options{}, full(fakeL1b{})...), dev, func(r *Request) { r.Entity, r.Atom, r.PinTeam = "customer", "customer.read", tm0 }, nil, ErrInvalidRequest},
		"unknown mode":               {NewComposerWith(authzOf(t, w, clk), Options{}, full(fakeL1b{})...), dev, func(r *Request) { r.Mode = "delete" }, nil, ErrInvalidRequest},
		"layer without fragment":     {NewComposerWith(authzOf(t, w, clk), Options{}, full(silentL1b{})...), dev, nil, nil, ErrLayerBroken},
		"plan error":                 {NewComposerWith(badAuthz{err: errBoom}, Options{}, full(fakeL1b{})...), dev, nil, nil, errBoom},
		"nil plan":                   {NewComposerWith(badAuthz{}, Options{}, full(fakeL1b{})...), dev, nil, nil, ErrBadPlan},
	} {
		q := &fakeQ{teams: baseTeams()}
		ctx := txCtx(q, usr(tc.a.n), epA)
		if tc.ctx != nil {
			ctx = tc.ctx(q)
		}
		r := Request{Actor: tc.a.actor(), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List}
		if tc.mod != nil {
			tc.mod(&r)
		}
		if got, err := tc.c.Compose(ctx, q, r); !errors.Is(err, tc.err) || got.pred.core != nil {
			t.Errorf("%s: got %v (where set: %v), want %v", name, err, got.pred.core != nil, tc.err)
		}
	}
}

var errBoom = errors.New("boom")

type layerX struct{ fakeL1b }

func (layerX) Layer() Layer { return "l9_other" }

type silentL1b struct{ fakeL1b }

func (silentL1b) Fragment(context.Context, db.Querier, Request, *authz.ActorSnapshot) (sqlb.Fragment, Meta, error) {
	return nil, Meta{}, nil
}

func TestCanonicalProvidersRefuseToRunAlone(t *testing.T) {
	w := newWorld(archetypes())
	snap := w.actors[usr(3)]
	for _, p := range []LayerProvider{NewL1Teams(w, nil), NewL1cOrg(nil), NewL2MemberType(nil, fakeFilter{}, fakeSrc("org")), NewL3Permission(nil)} {
		if f, _, err := p.Fragment(context.Background(), &fakeQ{}, Request{Alias: "i"}, snap); !errors.Is(err, ErrNoShared) || f != nil {
			t.Errorf("%s: %v", p.Layer(), err)
		}
	}
}

var fnCall = regexp.MustCompile(`[a-z_][a-z_0-9.]*\(`)

func TestNoPerRowFunctionInAnyFragment(t *testing.T) {
	ok := map[string]bool{"any(": true, "exists(": true, "in(": true, "select(": true, "coalesce(": true}
	for _, m := range fnCall.FindAllString(strings.ToLower(goldenText(t)), -1) {
		if !ok[m] {
			t.Errorf("function call %q in a composed fragment (no per-row functions, 01 4.4)", m)
		}
	}
}

func TestWriteIsReentrant(t *testing.T) {
	c, _ := newTestComposer(t, newWorld(archetypes()), "org")
	got, err := compose(t, c, arche("customer_org_mode"), &fakeQ{teams: baseTeams()}, "issue", uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	a, x := toSQL(t, got)
	b, y := sqlb.Bind(got.Predicate(), 5)
	if len(x) != len(y) || a == b || strings.Count(b, "$") != strings.Count(a, "$") {
		t.Fatalf("a second Write (count after list) must renumber from its own start:\n%s\n%s", a, b)
	}
}

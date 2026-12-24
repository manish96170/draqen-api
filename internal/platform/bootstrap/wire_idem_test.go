package bootstrap

import (
	"context"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type idemMod struct {
	name  string
	decl  map[string]router.IdemRoute
	panic bool
}

func (m idemMod) Name() string        { return m.name }
func (m idemMod) Register(*App) error { return nil }
func (m idemMod) IdempotencyRoutes(*App) map[string]router.IdemRoute {
	if m.panic {
		panic("boom")
	}
	return m.decl
}

func authOK(context.Context, *router.Request) error { return nil }

var idemTable = []router.Route{
	{Method: "PUT", Pattern: "/v1/things/{id}", OperationID: "putThing", Auth: "bearer", Idempotent: true},
	{Method: "POST", Pattern: "/v1/claims", OperationID: "claimThing", Auth: "bearer", Idempotent: true},
	{Method: "POST", Pattern: "/v1/far", OperationID: "farThing", Auth: "bearer", Idempotent: true, Pin: "other"},
}

func buildIdem(t *testing.T, claim func(string) bool, mods ...Module) error {
	t.Helper()
	o := fullOptions(apiEnv())
	o.Routes = idemTable
	o.Idempotency.ClaimOnly = claim
	a, err := BuildWith(context.Background(), o, db.ProfileAPI, mods...)
	if a != nil {
		_ = a.Close(context.Background())
	}
	return err
}

func claimThing(op string) bool { return op == "claimThing" }

func TestIdempotencyStoreBodyNeedsADeclaration(t *testing.T) {
	err := buildIdem(t, claimThing)
	if err == nil || !strings.Contains(err.Error(), "putThing: Idempotent operation has no mode") {
		t.Fatalf("an undeclared idempotent operation must not boot: %v", err)
	}
}

func TestIdempotencyModuleDeclaresStoreBody(t *testing.T) {
	m := idemMod{name: "things", decl: map[string]router.IdemRoute{"putThing": {Mode: router.IdemStoreBody, Authorize: authOK}}}
	if err := buildIdem(t, claimThing, m); err != nil {
		t.Fatal(err)
	}
}

func TestIdempotencyStoreBodyWithoutAuthorizerIsABootError(t *testing.T) {
	m := idemMod{name: "things", decl: map[string]router.IdemRoute{"putThing": {Mode: router.IdemStoreBody}}}
	err := buildIdem(t, claimThing, m)
	if err == nil || !strings.Contains(err.Error(), "putThing lacks the callback of its mode") {
		t.Fatalf("err = %v", err)
	}
}

func TestIdempotencyClaimOnlyStaysClaimOnly(t *testing.T) {
	decl := map[string]router.IdemRoute{"putThing": {Mode: router.IdemStoreBody, Authorize: authOK}, "claimThing": {Mode: router.IdemStoreBody, Authorize: authOK}}
	err := buildIdem(t, claimThing, idemMod{name: "things", decl: decl})
	if err == nil || !strings.Contains(err.Error(), "claimThing is claim-only and must be IdemWithhold") {
		t.Fatalf("a module cannot turn a claim-only route into a stored one: %v", err)
	}
}

func TestIdempotencyDeclarationErrors(t *testing.T) {
	ok := map[string]router.IdemRoute{"putThing": {Mode: router.IdemStoreBody, Authorize: authOK}}
	cases := map[string]struct {
		mods []Module
		want string
	}{
		"unknown id":     {[]Module{idemMod{name: "a", decl: map[string]router.IdemRoute{"nope": {Mode: router.IdemWithhold}}}}, `module "a": idempotency route "nope" is not in the route table`},
		"declared twice": {[]Module{idemMod{name: "a", decl: ok}, idemMod{name: "b", decl: ok}}, `module "b": idempotency route "putThing" is declared twice`},
		"panic":          {[]Module{idemMod{name: "a", panic: true}}, `module "a": IdempotencyRoutes panicked: boom`},
	}
	for name, c := range cases {
		if err := buildIdem(t, claimThing, c.mods...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

func TestIdempotencyOtherPinRouteIsSkipped(t *testing.T) {
	decl := map[string]router.IdemRoute{"putThing": {Mode: router.IdemStoreBody, Authorize: authOK}, "farThing": {Mode: router.IdemStoreBody, Authorize: authOK}}
	if err := buildIdem(t, claimThing, idemMod{name: "things", decl: decl}); err != nil {
		t.Fatalf("a route of another pin is not served by this process: %v", err)
	}
}

func TestIdempotencyOptionsRoutesAreNotMutated(t *testing.T) {
	base := map[string]router.IdemRoute{"claimThing": {Mode: router.IdemWithhold}}
	o := fullOptions(apiEnv())
	o.Routes, o.Idempotency.ClaimOnly, o.Idempotency.Routes = idemTable, claimThing, base
	m := idemMod{name: "things", decl: map[string]router.IdemRoute{"putThing": {Mode: router.IdemStoreBody, Authorize: authOK}}}
	a, err := BuildWith(context.Background(), o, db.ProfileAPI, m)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.Close(context.Background())
	if len(base) != 1 {
		t.Fatalf("caller map changed: %v", base)
	}
}

func TestIdempotencyUnknownInAnyPinIsABootError(t *testing.T) {
	decl := map[string]router.IdemRoute{"putThing": {Mode: router.IdemStoreBody, Authorize: authOK}, "ghost": {Mode: router.IdemWithhold}}
	err := buildIdem(t, claimThing, idemMod{name: "things", decl: decl})
	if err == nil || !strings.Contains(err.Error(), `module "things": idempotency route "ghost" is not in the route table`) {
		t.Fatalf("err = %v", err)
	}
}

func TestIdempotencyModeOfAnotherPinIsNotApplied(t *testing.T) {
	decl := map[string]router.IdemRoute{"putThing": {Mode: router.IdemStoreBody, Authorize: authOK}, "farThing": {Mode: router.IdemStoreBody, Authorize: authOK}}
	w := &wiring{o: Options{Routes: idemTable}, a: &App{}, mods: []Module{idemMod{name: "things", decl: decl}}}
	o, err := w.idemOptions()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := o.Routes["putThing"]; !ok {
		t.Error("the served route keeps its declared mode")
	}
	if _, ok := o.Routes["farThing"]; ok {
		t.Error("a route of a pin this process does not serve must not reach the registry")
	}
}

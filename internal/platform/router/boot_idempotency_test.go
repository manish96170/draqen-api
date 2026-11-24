package router_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type bootCase struct {
	routes []router.Route
	opts   router.IdempotencyOptions
	wire   bool
}

func okHandler(context.Context, *router.Request) (*router.Response, error) {
	return router.JSON(200, map[string]string{"ok": "1"}), nil
}

// boot builds, mounts and checks, the way the server entry point does.
func boot(t *testing.T, c bootCase) error {
	t.Helper()
	d := router.Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	w, err := router.NewIdempotencyWiring(d, &testkit.Idempotency{}, c.opts)
	if err != nil {
		t.Fatal(err)
	}
	if c.wire {
		d.Middleware = []router.Middleware{w.Middleware()}
	}
	reg, err := router.NewRegistry(c.routes, d)
	if err != nil {
		t.Fatal(err)
	}
	for _, rt := range c.routes {
		reg.Handle(rt.OperationID, okHandler)
	}
	reg.Mount(&mux{})
	return router.CheckIdempotencyBoot(c.routes, "", c.opts, func(op string) bool { return op == "claimOnly" }, w)
}

func goodOpts() router.IdempotencyOptions {
	return router.IdempotencyOptions{
		RevealOnce: func(op string) bool { return op == "mint" },
		Routes:     map[string]router.IdemRoute{"create": {Mode: router.IdemWithhold}},
	}
}

func goodRoutes() []router.Route {
	return []router.Route{
		{Method: "POST", Pattern: "/v1/things", OperationID: "create", Idempotent: true},
		{Method: "POST", Pattern: "/v1/mint", OperationID: "mint", Idempotent: true},
		{Method: "PUT", Pattern: "/v1/claim", OperationID: "claimOnly", Idempotent: true},
		{Method: "GET", Pattern: "/v1/things", OperationID: "list"},
	}
}

func TestIdemBootClean(t *testing.T) {
	if err := boot(t, bootCase{goodRoutes(), goodOpts(), true}); err != nil {
		t.Fatal(err)
	}
}

func TestIdemBootNegatives(t *testing.T) {
	extra := func(r router.Route) []router.Route { return append(goodRoutes(), r) }
	noMode := goodOpts()
	stale := goodOpts()
	stale.Routes["ghost"] = router.IdemRoute{}
	cases := map[string]struct {
		c    bootCase
		want string
	}{
		"middleware missing from Deps.Middleware": {bootCase{goodRoutes(), goodOpts(), false}, "0 of 4 routes"},
		"route added without a mode":              {bootCase{extra(router.Route{Method: "POST", Pattern: "/v1/new", OperationID: "added", Idempotent: true}), noMode, true}, "added: Idempotent operation has no mode"},
		"idempotent GET never claimed":            {bootCase{extra(router.Route{Method: "GET", Pattern: "/v1/g", OperationID: "getIdem", Idempotent: true}), withMode(goodOpts(), "getIdem"), true}, "getIdem: Idempotent route is GET"},
		"idempotent DELETE never claimed":         {bootCase{extra(router.Route{Method: "DELETE", Pattern: "/v1/d", OperationID: "del", Idempotent: true}), withMode(goodOpts(), "del"), true}, "del: Idempotent route is DELETE"},
		"mode for unknown operation":              {bootCase{goodRoutes(), stale, true}, "ghost: mode listed"},
	}
	for name, tc := range cases {
		err := boot(t, tc.c)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want error containing %q, got %v", name, tc.want, err)
		}
	}
}

func withMode(o router.IdempotencyOptions, op string) router.IdempotencyOptions {
	o.Routes[op] = router.IdemRoute{}
	return o
}

func TestIdemBootNilInputsFailClosed(t *testing.T) {
	if err := router.CheckIdempotencyBoot(goodRoutes(), "", goodOpts(), func(string) bool { return false }, nil); err == nil {
		t.Fatal("nil wiring must fail")
	}
	if err := router.CheckIdempotencyBoot(goodRoutes(), "", router.IdempotencyOptions{}, func(string) bool { return false }, &router.IdempotencyWiring{}); err == nil {
		t.Fatal("nil RevealOnce must fail")
	}
}

// The generated table is not committed: a missing or empty table fails here, it never skips.
func TestIdemBootGeneratedRoutes(t *testing.T) {
	if len(gen.Routes) == 0 || len(gen.Routes) != len(gen.Meta) {
		t.Fatalf("generated table: %d routes, %d meta (run make gen-platform)", len(gen.Routes), len(gen.Meta))
	}
	claim := map[string]bool{}
	reveal := map[string]bool{}
	for _, m := range gen.Meta {
		claim[m.OperationID], reveal[m.OperationID] = m.IdempotentClaimOnly, m.RevealOnce
	}
	o := router.IdempotencyOptions{RevealOnce: func(op string) bool { return reveal[op] }, Routes: map[string]router.IdemRoute{}}
	d := router.Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	w, err := router.NewIdempotencyWiring(d, &testkit.Idempotency{}, o)
	if err != nil {
		t.Fatal(err)
	}
	d.Middleware = []router.Middleware{w.Middleware()}
	reg, err := router.NewRegistry(gen.Routes, d)
	if err != nil {
		t.Fatal(err)
	}
	for _, rt := range gen.Routes {
		reg.Handle(rt.OperationID, okHandler)
	}
	reg.Mount(&mux{})
	check := func(rs []router.Route) error {
		return router.CheckIdempotencyBoot(rs, "", o, func(op string) bool { return claim[op] }, w)
	}
	if err := check(gen.Routes); err != nil {
		t.Fatal(err)
	}
	added := append(append([]router.Route(nil), gen.Routes...), router.Route{Method: "POST", Pattern: "/v1/zz", OperationID: "zzNew", Idempotent: true})
	if err := check(added); err == nil || !strings.Contains(err.Error(), "zzNew") {
		t.Fatalf("a route added to the table without a mode must fail: %v", err)
	}
}

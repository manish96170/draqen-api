package router_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

var u87Routes = append(append([]router.Route(nil), idemRoutes...),
	router.Route{Method: "PUT", Pattern: "/v1/claim", OperationID: "claimOnly", Auth: "bearer", Idempotent: true},
	router.Route{Method: "POST", Pattern: "/v1/batch", OperationID: "batch", Auth: "bearer", Idempotent: true})

func u87Opts(f *idemFix) router.IdempotencyOptions {
	o := f.opts
	o.Routes = map[string]router.IdemRoute{"createThing": o.Routes["createThing"], "patchThing": o.Routes["patchThing"],
		"createIssue": {Mode: router.IdemWithhold}, "unlisted": {Mode: router.IdemWithhold}, "batch": {Mode: router.IdemWithhold}}
	o.ClaimOnly = func(op string) bool { return op == "claimOnly" }
	return o
}

// u87Build mounts routes with cfg and returns the handler, the per-operation run counter and the NewRegistry error.
func u87Build(t *testing.T, f *idemFix, routes []router.Route, cfg *router.IdempotencyConfig, extra ...router.Middleware) (http.Handler, *atomic.Int32, error) {
	t.Helper()
	d := router.Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Clock: f.clk, Idempotency: cfg}
	svc, _ := tenancy.NewService(f.ws, f.mem, f.clk)
	am, _ := router.AuthMW(d, f.authn, f.fix.opts)
	tm, _ := router.TenancyMW(d, svc, f.tOpts)
	d.Middleware = append([]router.Middleware{am, tm, rateMW(t, d)}, extra...)
	s, err := router.NewRegistry(routes, d)
	if err != nil {
		return nil, nil, err
	}
	var n atomic.Int32
	for _, rt := range routes {
		s.Handle(rt.OperationID, func(context.Context, *router.Request) (*router.Response, error) {
			n.Add(1)
			return router.Created(map[string]string{"ok": "1"}), nil
		})
	}
	m := &amux{}
	s.Mount(m)
	return m.h, &n, nil
}

// B01: the registry refuses to exist without the wiring, and with it the same key never runs twice.
func TestU87OmittedWiringIsABootError(t *testing.T) {
	f := newIdemFix(t, nil)
	if _, _, err := u87Build(t, f, u87Routes, nil); err == nil || !strings.Contains(err.Error(), "Deps.Idempotency is required") {
		t.Fatalf("idempotent routes without wiring must not build: %v", err)
	}
	if _, _, err := u87Build(t, f, []router.Route{{Method: "GET", Pattern: "/v1/x", OperationID: "x", Auth: "bearer"}}, nil); err != nil {
		t.Fatalf("a registry without idempotent routes needs no wiring: %v", err)
	}
	h, n, err := u87Build(t, f, u87Routes, &router.IdempotencyConfig{Store: f.store, Options: u87Opts(f)})
	if err != nil {
		t.Fatal(err)
	}
	f.h = h
	for i := 0; i < 2; i++ {
		f.do("POST", "/v1/things", "key-a", "k1", `{}`)
	}
	if n.Load() != 1 {
		t.Fatalf("one key ran the handler %d times", n.Load())
	}
}

// The caller also listing IdempotencyMW in Deps.Middleware cannot double-claim.
func TestU87DuplicateMiddlewareIsHarmless(t *testing.T) {
	f := newIdemFix(t, nil)
	o := u87Opts(f)
	im, err := router.IdempotencyMW(router.Deps{}, f.store, o)
	if err != nil {
		t.Fatal(err)
	}
	h, n, err := u87Build(t, f, u87Routes, &router.IdempotencyConfig{Store: f.store, Options: o}, im)
	if err != nil {
		t.Fatal(err)
	}
	f.h = h
	for i := 0; i < 2; i++ {
		if w := f.do("POST", "/v1/things", "key-a", "k1", `{}`); w.Code >= 400 {
			t.Fatalf("status %d", w.Code)
		}
	}
	if n.Load() != 1 {
		t.Fatalf("ran %d times", n.Load())
	}
}

// B03: a claim-only operation never stores a response, with or without a Routes entry, and a conflicting mode is a boot error.
func TestU87ClaimOnlyNeverStoresBody(t *testing.T) {
	f := newIdemFix(t, nil)
	h, _, err := u87Build(t, f, u87Routes, &router.IdempotencyConfig{Store: f.store, Options: u87Opts(f)})
	if err != nil {
		t.Fatal(err)
	}
	f.h = h
	f.do("PUT", "/v1/claim", "key-a", "c1", `{}`)
	if s := f.store.log.String(); strings.Contains(s, "complete") || !strings.Contains(s, "withhold") {
		t.Fatalf("claim-only stored a body: %q", s)
	}
	o := u87Opts(f)
	o.Routes["claimOnly"] = router.IdemRoute{Mode: router.IdemStoreBody, Authorize: func(context.Context, *router.Request) error { return nil }}
	if _, _, err := u87Build(t, f, u87Routes, &router.IdempotencyConfig{Store: f.store, Options: o}); err == nil {
		t.Fatal("claim-only with IdemStoreBody must be a boot error")
	}
}

// M01: the options are a snapshot; mutating the caller's map after boot changes nothing.
func TestU87OptionsAreSnapshotted(t *testing.T) {
	f := newIdemFix(t, nil)
	o := u87Opts(f)
	h, _, err := u87Build(t, f, u87Routes, &router.IdempotencyConfig{Store: f.store, Options: o})
	if err != nil {
		t.Fatal(err)
	}
	f.h = h
	o.Routes["createThing"] = router.IdemRoute{Mode: router.IdemStoreBody}
	delete(o.Routes, "patchThing")
	if w := f.do("POST", "/v1/things", "key-a", "k2", `{}`); w.Code != 201 {
		t.Fatalf("status %d", w.Code)
	}
	if w := f.do("POST", "/v1/things", "key-a", "k2", `{}`); w.Header().Get("Idempotent-Replay") != "true" {
		t.Fatal("snapshot lost: replay expected")
	}
}

func TestU87BootNegatives(t *testing.T) {
	f := newIdemFix(t, nil)
	extra := func(r router.Route) []router.Route { return append(append([]router.Route(nil), u87Routes...), r) }
	with := func(mut func(*router.IdempotencyOptions)) *router.IdempotencyConfig {
		o := u87Opts(f)
		mut(&o)
		return &router.IdempotencyConfig{Store: f.store, Options: o}
	}
	none := func(*router.IdempotencyOptions) {}
	cases := map[string]struct {
		routes []router.Route
		cfg    *router.IdempotencyConfig
		want   string
	}{
		"route added without a mode":   {extra(router.Route{Method: "POST", Pattern: "/v1/new", OperationID: "added", Auth: "bearer", Idempotent: true}), with(none), "added: Idempotent operation has no mode"},
		"idempotent GET never claimed": {extra(router.Route{Method: "GET", Pattern: "/v1/g", OperationID: "getIdem", Auth: "bearer", Idempotent: true}), with(none), "getIdem: Idempotent route is GET"},
		"idempotent DELETE":            {extra(router.Route{Method: "DELETE", Pattern: "/v1/d", OperationID: "del", Auth: "bearer", Idempotent: true}), with(none), "del: Idempotent route is DELETE"},
		"mode for unknown operation":   {u87Routes, with(func(o *router.IdempotencyOptions) { o.Routes["ghost"] = router.IdemRoute{} }), "ghost: mode listed"},
		"ClaimOnly missing":            {u87Routes, with(func(o *router.IdempotencyOptions) { o.ClaimOnly = nil }), "ClaimOnly is required"},
		"required key route unmarked":  {extra(router.Route{Method: "POST", Pattern: "/v1/c2", OperationID: "create2", Auth: "bearer"}), with(func(o *router.IdempotencyOptions) { o.RequireKey = func(op string) bool { return op == "create2" } }), "create2: a key is required"},
		"nil store":                    {u87Routes, &router.IdempotencyConfig{Options: u87Opts(f)}, "needs a Store"},
	}
	for name, tc := range cases {
		if _, _, err := u87Build(t, f, tc.routes, tc.cfg); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want error containing %q, got %v", name, tc.want, err)
		}
	}
}

var _ = testkit.NewClock

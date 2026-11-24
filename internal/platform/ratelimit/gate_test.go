package ratelimit

import (
	"context"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

var listRoute = &router.Route{Method: "GET", Pattern: "/v1/issues", OperationID: "listIssues",
	Cost: router.CostSpec{PerItem: 3, ItemParam: "first", Includes: map[string]int{"children": 50}}}

type rigG struct {
	e   *Engine
	st  *memStore
	clk *clock.FakeClock
	h   router.Handler
}

func newRig(t *testing.T, mod func(*Config), handler router.Handler, o GateOptions) *rigG {
	t.Helper()
	clk := clock.Fake(t0)
	r := &rigG{clk: clk, st: newMem(clk)}
	r.e = newEngine(t, clk, r.st, mod)
	g, err := NewGate(r.e, o)
	if err != nil {
		t.Fatal(err)
	}
	mw, err := router.RateLimitMW(router.Deps{}, g)
	if err != nil {
		t.Fatal(err)
	}
	r.h = mw(handler)
	return r
}

func (r *rigG) call(rt *router.Route, query string, a reqctx.Actor, cost float64) (*router.Response, bool) {
	q, _ := url.ParseQuery(query)
	req := &router.Request{Route: rt, Query: q, Actor: a, Meta: &reqctx.Meta{RequestID: "r1", IP: "203.0.113.7", Cost: &reqctx.Cost{}}}
	req.Meta.Cost.Add(cost)
	resp, _ := r.h(context.Background(), req)
	return resp, resp != nil
}

var keyActor = reqctx.Actor{WorkspaceID: wsA, UserID: userU, ActorID: userU, ActorType: "user", Credential: reqctx.Credential{Kind: "api_key"}}

func okHandler(ran *bool) router.Handler {
	return func(context.Context, *router.Request) (*router.Response, error) {
		*ran = true
		return router.JSON(200, "ok"), nil
	}
}

func TestMiddlewareHeadersOnSuccessAndDenial(t *testing.T) {
	var ran bool
	r := newRig(t, func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {1, 3_000_000}} }, okHandler(&ran), GateOptions{})
	resp, _ := r.call(listRoute, "first=50", keyActor, 0)
	h := resp.Headers
	if resp.Status != 200 || !ran || h.Get("X-RateLimit-Requests-Limit") != "1" || h.Get("X-RateLimit-Requests-Remaining") != "0" || h.Get("X-Complexity") != "150" {
		t.Fatalf("%d %v", resp.Status, h)
	}
	ran = false
	resp, _ = r.call(listRoute, "first=50", keyActor, 0)
	if resp.Status != 429 || ran || resp.Headers.Get("Retry-After") != "3600" || resp.Headers.Get("X-RateLimit-Requests-Remaining") != "0" || resp.Headers.Get("X-Complexity") != "0" {
		t.Fatalf("%d %v", resp.Status, resp.Headers)
	}
}

func TestMiddlewareCostExceededNotRetryableAndHandlerNotRun(t *testing.T) {
	var ran bool
	r := newRig(t, nil, okHandler(&ran), GateOptions{})
	resp, _ := r.call(listRoute, "first=250&include=children", keyActor, 0)
	if resp.Status != 429 || ran || resp.Headers.Get("Retry-After") != "" || resp.Headers.Get("X-RateLimit-Requests-Remaining") != "2500" {
		t.Fatalf("%d %v %s", resp.Status, resp.Headers, resp.Raw)
	}
}

func TestSettleRefundsIncludeRoutesOnlyAndSilenceNeverRefunds(t *testing.T) {
	var ran bool
	r := newRig(t, nil, okHandler(&ran), GateOptions{DeclaredOnly: map[string]bool{"syncIssues": true}})
	resp, _ := r.call(listRoute, "first=50&include=children", keyActor, 400)
	if resp.Headers.Get("X-Complexity") != "400" {
		t.Fatalf("actual cost: %v", resp.Headers)
	}
	res, _ := r.e.Admit(context.Background(), SubjectOf(&router.Request{Actor: keyActor}), listRoute, 0)
	if res.ComplexityRemaining != 3_000_000-400 {
		t.Fatalf("refund to actual: %d", res.ComplexityRemaining)
	}
	r.call(listRoute, "first=50&include=children", keyActor, 0)
	res, _ = r.e.Admit(context.Background(), SubjectOf(&router.Request{Actor: keyActor}), listRoute, 0)
	if res.ComplexityRemaining != 3_000_000-400-2650 {
		t.Fatalf("a handler that reported nothing keeps the declared cost: %d", res.ComplexityRemaining)
	}
	r.call(&router.Route{Method: "POST", Pattern: "/v1/issues/query", OperationID: "syncIssues", Cost: listRoute.Cost}, "first=50&include=children", keyActor, 1)
	r.call(listRoute, "first=50&include=children&count=true", keyActor, 1)
	res, _ = r.e.Admit(context.Background(), SubjectOf(&router.Request{Actor: keyActor}), listRoute, 0)
	if res.ComplexityRemaining != 3_000_000-400-2650-2*2650 {
		t.Fatalf("declared-only routes are never settled: %d", res.ComplexityRemaining)
	}
}

func TestSignedRoutesAndBootErrors(t *testing.T) {
	var ran bool
	r := newRig(t, nil, okHandler(&ran), GateOptions{})
	resp, _ := r.call(&router.Route{Method: "POST", Pattern: "/webhooks/in/x", Auth: "signed"}, "", reqctx.Actor{}, 0)
	if resp.Status != 200 || resp.Headers.Get("X-RateLimit-Requests-Limit") != "" {
		t.Fatalf("signed routes keep their own limiter: %v", resp.Headers)
	}
	var nilGate *Gate
	if _, err := router.RateLimitMW(router.Deps{}, nilGate); err == nil {
		t.Fatal("typed-nil gate is a boot error")
	}
	if _, err := New(Config{}); err == nil {
		t.Fatal("missing store")
	}
	if _, err := NewGate(nil, GateOptions{}); err == nil {
		t.Fatal("missing limiter")
	}
}

func TestEndpointNameHeader(t *testing.T) {
	var ran bool
	ov := &fakeOv{mult: 1, rows: map[uuid.UUID][]Override{wsA: {{Kind: "workspace", Endpoints: map[string]int64{"GET /v1/issues": 5}}}}}
	r := newRig(t, func(c *Config) { c.Plans, c.Overrides = ov, ov }, okHandler(&ran), GateOptions{})
	resp, _ := r.call(listRoute, "", keyActor, 0)
	h := resp.Headers
	if h.Get("X-RateLimit-Endpoint-Name") != "GET /v1/issues" || h.Get("X-RateLimit-Endpoint-Requests-Limit") != "5" || h.Get("X-RateLimit-Endpoint-Requests-Remaining") != "4" {
		t.Fatalf("%v", h)
	}
}

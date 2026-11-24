package ratelimit

import (
	"context"
	"math"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// M04: a commit whose acknowledgement is lost is resent with the same batch id and charged once; a failed usage write is reported.
func TestLostAckDoesNotDoubleCharge(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	ctx := context.Background()
	e := newEngine(t, clk, st, nil)
	for i := 0; i < 7; i++ {
		_, _ = e.Admit(ctx, sub(wsA), getRoute, 1)
	}
	e.Record(UsageEvent{Workspace: wsA, CredID: userU, CredKind: "api_key", Endpoint: "GET /v1/things", Cost: 1, Status: 200})
	st.ackLost = true
	if err := e.Flush(ctx); err == nil {
		t.Fatal("a lost acknowledgement is an error")
	}
	if err := e.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	for k, v := range st.lvl {
		if k.Dim == "requests" && k.Kind == "user" && (v.Level < 6.9 || v.Level > 7.1) {
			t.Fatalf("level %v, want 7: the retried batch was charged twice", v.Level)
		}
	}
	if len(st.rows) != 1 {
		t.Fatalf("%d usage rows, want 1", len(st.rows))
	}
}

func TestUsageWriteFailureIsNotHidden(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	m := &counter{}
	e := newEngine(t, clk, st, func(c *Config) { c.Metrics = m })
	e.Record(UsageEvent{Workspace: wsA, CredID: userU, CredKind: "api_key", Endpoint: "GET /x", Cost: 1, Status: 200})
	st.ackLost = true
	if err := e.Flush(context.Background()); err == nil || m.get("ratelimit.usage_flush_failed") != 1 {
		t.Fatalf("usage failure hidden: %v", err)
	}
}

// B05: an api_key override throttles that key only; the user's other keys keep the shared bucket.
func TestAPIKeyOverrideMatchesTheKeyOnly(t *testing.T) {
	clk := clock.Fake(t0)
	k1, k2 := uuid.NewString(), uuid.NewString()
	ov := &fakeOv{mult: 1, rows: map[uuid.UUID][]Override{wsA: {{Kind: "api_key", Subject: k1, Requests: i64(1)}}}}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Plans, c.Overrides = ov, ov })
	s1, s2 := sub(wsA), sub(wsA)
	s1.KeyID, s2.KeyID = k1, k2
	ctx := context.Background()
	if _, err := e.Admit(ctx, s1, getRoute, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Admit(ctx, s1, getRoute, 1); err == nil {
		t.Fatal("the emergency key override did not throttle the key")
	}
	if res, err := e.Admit(ctx, s2, getRoute, 1); err != nil || res.RequestsLimit != 2500 {
		t.Fatalf("another key of the user is unaffected: %+v %v", res, err)
	}
	ov.rows[wsA] = nil
	e.Invalidate(wsA)
	if _, err := e.Admit(ctx, s1, getRoute, 1); err != nil {
		t.Fatalf("a revoked override applies at the next request: %v", err)
	}
}

// B06: RULE-46 defaults are enforced, multiplied by the plan multiplier.
func TestEndpointDefaultsScaleWithPlan(t *testing.T) {
	clk := clock.Fake(t0)
	ov := &fakeOv{mult: 2}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Plans = ov; c.Aggregate = Limits{Requests: -1} })
	r := &router.Route{Method: "POST", Pattern: "/v1/issues/batch-update"}
	for i := 0; i < 601; i++ {
		if _, err := e.Admit(context.Background(), sub(wsA), r, 1); (err != nil) != (i == 600) {
			t.Fatalf("request %d: %v", i, err)
		}
	}
}

// M06: the override cache is bounded and keeps no per-invalidation state.
func TestOverrideCacheIsBounded(t *testing.T) {
	clk := clock.Fake(t0)
	ov := &fakeOv{mult: 1}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Plans, c.Overrides, c.MaxOverrideCache = ov, ov, 8 })
	for i := 0; i < 500; i++ {
		ws := uuid.New()
		e.Invalidate(ws)
		_, _ = e.Admit(context.Background(), Subject{Kind: "user", ID: "u", Workspace: ws}, getRoute, 1)
	}
	if n := len(e.oc.m); n > 8 || len(e.oc.loads) != 0 {
		t.Fatalf("cache %d entries, %d load states", n, len(e.oc.loads))
	}
}

// M07: hostile numbers are refused, never converted.
func TestHostileNumbersAreRefused(t *testing.T) {
	for _, s := range []router.CostSpec{{Base: -1}, {Base: math.NaN()}, {PerItem: math.Inf(1)}, {PerItem: -3, ItemParam: "first"}} {
		if got := Estimate(s, url.Values{}); !math.IsInf(got, 1) {
			t.Errorf("%+v priced at %v", s, got)
		}
	}
	clk := clock.Fake(t0)
	bad := []Override{{Kind: "user", Subject: userU.String(), Multiplier: f64(math.Inf(1)), Requests: i64(math.MaxInt64)},
		{Kind: "workspace", Multiplier: f64(math.NaN()), Endpoints: map[string]int64{"GET /v1/things": -5}}}
	ov := &fakeOv{mult: 1, rows: map[uuid.UUID][]Override{wsA: bad}}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Plans, c.Overrides = ov, ov })
	if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); code(err) != "service_unavailable" {
		t.Fatalf("a malformed matching override must deny, not fall back to a larger default: %v", err)
	}
	ov.rows[wsA] = []Override{{Kind: "user", Subject: userU.String(), Multiplier: f64(0.0001)}}
	e.Invalidate(wsA)
	if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); code(err) != "service_unavailable" {
		t.Fatalf("a multiplier that leaves no whole request must deny: %v", err)
	}
	if _, err := newEngine(t, clk, newMem(clk), func(c *Config) { c.Plans = &fakeOv{mult: math.Inf(1)} }).
		Admit(context.Background(), sub(wsA), getRoute, 1); err == nil {
		t.Fatal("an infinite plan multiplier must deny")
	}
	e.Record(UsageEvent{Workspace: wsA, Cost: math.Inf(1)})
	e.Record(UsageEvent{Workspace: wsA, Cost: math.NaN()})
	if satAdd(math.MaxInt64, 5) != math.MaxInt64 {
		t.Fatal("usage sum wrapped")
	}
}

func TestTypedNilLimiterIsABootError(t *testing.T) {
	var e *Engine
	if _, err := NewGate(e, GateOptions{}); err == nil {
		t.Fatal("typed-nil Limiter accepted")
	}
}

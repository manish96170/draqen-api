package router_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

type usageStub struct {
	n   int64
	err error
}

func (u usageStub) UsedChecked(context.Context, uuid.UUID, string, string) (int64, error) {
	return u.n, u.err
}

var _ router.UsageReader = (*usage.Buffered)(nil)

func entEngine(t *testing.T, plan map[string]string) *entitlements.Engine {
	t.Helper()
	p := map[string]json.RawMessage{}
	for k, v := range plan {
		p[k] = json.RawMessage(v)
	}
	feats := []entitlements.Feature{
		{Key: "rules", Kind: "boolean", Default: json.RawMessage("false")},
		{Key: "members.max", Kind: "limit", Default: json.RawMessage("0")},
	}
	src := &testkit.EntSource{Snap: entitlements.Snapshot{PlanKey: "pro", Features: feats, Plan: p}}
	e, err := entitlements.New(entitlements.Deps{Source: src, Epochs: &testkit.EntEpochs{}, Clock: clock.Fake(time.Unix(1_800_000_000, 0)), Errors: renderer{}})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

type renderer struct{}

func (renderer) Required(r *entitlements.RequiredError) error {
	e := apperr.EntitlementRequired(r.Feature)
	if r.HasLimit {
		e.Extensions["limit"], e.Extensions["used"] = r.Limit, r.Used
	}
	return e
}

func runEnt(t *testing.T, e entitlements.Service, o router.EntitlementOptions, key string, ws uuid.UUID) (*router.Response, bool) {
	t.Helper()
	mw, err := router.EntitlementMW(router.Deps{}, e, o)
	if err != nil {
		t.Fatal(err)
	}
	ran := false
	h := mw(func(context.Context, *router.Request) (*router.Response, error) {
		ran = true
		return router.JSON(200, "ok"), nil
	})
	resp, err := h(context.Background(), &router.Request{Route: &router.Route{Entitlement: key, OperationID: "op"}, Actor: reqctx.Actor{WorkspaceID: ws}, Meta: &reqctx.Meta{}})
	if err != nil {
		t.Fatal(err)
	}
	return resp, ran
}

func TestEntitlementOffDeniesWithExtensions(t *testing.T) {
	e := entEngine(t, map[string]string{"rules": "false"})
	resp, ran := runEnt(t, e, router.EntitlementOptions{}, "rules", wsA)
	if ran || (resp.Status != 403 && resp.Status != 402) {
		t.Fatalf("ran=%v status=%d", ran, resp.Status)
	}
	var body struct{ Code, Feature string }
	var raw map[string]any
	_ = json.Unmarshal(resp.Raw, &raw)
	if ext, _ := raw["extensions"].(map[string]any); ext == nil || ext["feature"] != "rules" {
		t.Fatalf("%s %v", resp.Raw, body)
	}
}

func TestEntitlementOnRunsAndEmptyKeyIsFree(t *testing.T) {
	e := entEngine(t, map[string]string{"rules": "true"})
	if _, ran := runEnt(t, e, router.EntitlementOptions{}, "rules", wsA); !ran {
		t.Fatal("entitled route must run")
	}
	if _, ran := runEnt(t, e, router.EntitlementOptions{}, "", wsA); !ran {
		t.Fatal("route without x-entitlement must run")
	}
	if resp, ran := runEnt(t, e, router.EntitlementOptions{}, "rules", uuid.Nil); ran || resp.Status != 403 {
		t.Fatal("no workspace: refused")
	}
}

func TestEntitlementLimitUsesUsageAndFailsClosedOnReadError(t *testing.T) {
	e := entEngine(t, map[string]string{"members.max": "5"})
	lim := map[string]router.EntitlementLimit{"members.max": {Metric: "members", Dimension: ""}}
	for _, c := range []struct {
		u    usageStub
		want int
	}{{usageStub{n: 4}, 200}, {usageStub{n: 5}, 403}, {usageStub{n: -1}, 403}, {usageStub{err: errors.New("db down")}, 503}} {
		resp, ran := runEnt(t, e, router.EntitlementOptions{Limits: lim, Usage: c.u}, "members.max", wsA)
		if resp.Status != c.want || ran != (c.want == 200) {
			t.Fatalf("%+v: status %d ran %v", c.u, resp.Status, ran)
		}
	}
}

func TestEntitlementMWBootErrors(t *testing.T) {
	e := entEngine(t, nil)
	var nilEnt *entitlements.Engine
	for _, c := range []struct {
		e entitlements.Service
		o router.EntitlementOptions
	}{{nil, router.EntitlementOptions{}}, {nilEnt, router.EntitlementOptions{}}, {e, router.EntitlementOptions{Limits: map[string]router.EntitlementLimit{"k": {}}}}} {
		if _, err := router.EntitlementMW(router.Deps{}, c.e, c.o); err == nil {
			t.Fatal("must be a boot error")
		}
	}
}

type failSink struct {
	testkit.UsageSink
	err error
}

func (s *failSink) Total(context.Context, uuid.UUID, time.Time, string, string) (int64, error) {
	return 0, s.err
}

func TestRealBufferedReadErrorDeniesTheLimitCheck(t *testing.T) {
	e := entEngine(t, map[string]string{"members.max": "5"})
	sink := &failSink{err: errors.New("db down")}
	m, err := usage.New(usage.Deps{Sink: sink, Clock: clock.Fake(time.Unix(1_800_000_000, 0)), Limits: e, Notify: &testkit.UsageNotes{}})
	if err != nil {
		t.Fatal(err)
	}
	lim := map[string]router.EntitlementLimit{"members.max": {Metric: "api_requests"}}
	resp, ran := runEnt(t, e, router.EntitlementOptions{Limits: lim, Usage: m}, "members.max", wsA)
	if ran || resp.Status != 503 {
		t.Fatalf("a failed read must deny: ran=%v status=%d (Meter.Used would have said MaxInt64 only by accident)", ran, resp.Status)
	}
	sink.err = nil
	if resp, ran := runEnt(t, e, router.EntitlementOptions{Limits: lim, Usage: m}, "members.max", wsA); !ran || resp.Status != 200 {
		t.Fatalf("healthy read allows: %d", resp.Status)
	}
}

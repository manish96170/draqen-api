package entitlements_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
)

func denial(t *testing.T, mut func(*pe.Snapshot), key string) *entitlements.EntitlementError {
	t.Helper()
	s, _, _ := newSvc(t, func(sn *pe.Snapshot) { sn.Features = allFeatures(); sn.Plan = seedMatrix().Values["free"]; mut(sn) })
	var ee *entitlements.EntitlementError
	if !errors.As(s.Require(context.Background(), ws, key), &ee) {
		t.Fatalf("%s must be denied", key)
	}
	return ee
}

func TestStatus402Versus403(t *testing.T) {
	up := denial(t, func(*pe.Snapshot) {}, "sla")
	internal := denial(t, func(sn *pe.Snapshot) {
		sn.PlanKey = "internal"
		sn.Plan = map[string]json.RawMessage{"sla": raw("false")}
	}, "sla")
	licence := denial(t, func(sn *pe.Snapshot) {
		sn.PlanKey = "plus"
		sn.License = map[string]json.RawMessage{"rules": raw("true")}
	}, "sla")
	unknown := denial(t, func(*pe.Snapshot) {}, "nope")
	cases := []struct {
		name       string
		e          *entitlements.EntitlementError
		cfg, want  int
		upgradable bool
	}{
		{"upgradable, configured 402", up, 402, 402, true},
		{"upgradable, default config", up, 0, 403, true},
		{"upgradable, configured 403", up, 403, 403, true},
		{"internal plan, configured 402", internal, 402, 403, false},
		{"licence lacks key, configured 402", licence, 402, 403, false},
		{"unknown key, configured 402", unknown, 402, 403, false},
	}
	for _, c := range cases {
		if c.e.Upgradable != c.upgradable || c.e.Status(c.cfg) != c.want {
			t.Errorf("%s: upgradable %v status %d, want %v %d", c.name, c.e.Upgradable, c.e.Status(c.cfg), c.upgradable, c.want)
		}
	}
}

func TestAppErrorShape(t *testing.T) {
	ee := denial(t, func(*pe.Snapshot) {}, "sla")
	ae := ee.AppError(402)
	if ae.Code != apperr.CodeEntitlementRequired || ae.Status != 402 || ae.MessageKey != "entitlement.required.sla" {
		t.Fatalf("app error = %#v", ae)
	}
	for k, want := range map[string]any{"feature": "sla", "required_plan": "plus", "current_plan": "free", "kind": "feature"} {
		if ae.Extensions[k] != want {
			t.Errorf("extensions.%s = %v, want %v", k, ae.Extensions[k], want)
		}
	}
	if _, has := ae.Extensions["limit"]; has {
		t.Error("a feature denial carries no limit")
	}
	status, body := apperr.Policy{EntitlementStatus: 402}.Render(ae, "req", "en")
	var p struct {
		Code       string
		Extensions map[string]any
	}
	if status != 402 || json.Unmarshal(body, &p) != nil || p.Code != "entitlement_required" || p.Extensions["required_plan"] != "plus" {
		t.Fatalf("rendered %d %s", status, body)
	}
	if st, _ := apperr.Problem(ee.AppError(0), "req", "en"); st != 403 {
		t.Fatalf("default status = %d, want 403", st)
	}
}

func TestLimitDenialShape(t *testing.T) {
	s, _, _ := newSvc(t, func(sn *pe.Snapshot) { sn.Features = allFeatures(); sn.Plan = seedMatrix().Values["free"] })
	var ee *entitlements.EntitlementError
	if !errors.As(s.RequireLimit(context.Background(), ws, "issues.max", 250, 1), &ee) {
		t.Fatal("issue 251 must be denied")
	}
	ae := ee.AppError(402)
	if ae.Extensions["kind"] != "limit" || ae.Extensions["limit"] != int64(250) || ae.Extensions["used"] != int64(250) || ae.Extensions["required_plan"] != "pro" {
		t.Fatalf("extensions = %#v", ae.Extensions)
	}
}

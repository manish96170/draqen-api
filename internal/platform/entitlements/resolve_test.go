package entitlements_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

func TestResolutionOrder(t *testing.T) {
	past, future := t0.Add(-time.Hour), t0.Add(time.Hour)
	cases := []struct {
		name string
		mut  func(*entitlements.Snapshot)
		want bool
	}{
		{"default only", nil, false},
		{"plan grants", func(s *entitlements.Snapshot) { s.Plan = map[string]json.RawMessage{"rules": raw("true")} }, true},
		{"license beats plan", func(s *entitlements.Snapshot) {
			s.Plan = map[string]json.RawMessage{"rules": raw("false")}
			s.License = map[string]json.RawMessage{"rules": raw("true")}
		}, true},
		{"override false beats license and plan", func(s *entitlements.Snapshot) {
			s.Plan = map[string]json.RawMessage{"rules": raw("true")}
			s.License = map[string]json.RawMessage{"rules": raw("true")}
			s.Overrides = []entitlements.Override{{Key: "rules", Value: raw("false")}}
		}, false},
		{"expired override ignored", func(s *entitlements.Snapshot) {
			s.Plan = map[string]json.RawMessage{"rules": raw("true")}
			s.Overrides = []entitlements.Override{{Key: "rules", Value: raw("false"), ExpiresAt: &past}}
		}, true},
		{"unexpired override applies", func(s *entitlements.Snapshot) {
			s.Overrides = []entitlements.Override{{Key: "rules", Value: raw("true"), ExpiresAt: &future}}
		}, true},
		{"add-on raises", func(s *entitlements.Snapshot) { s.Addons = map[string]json.RawMessage{"rules": raw("true")} }, true},
		{"add-on false never lowers plan", func(s *entitlements.Snapshot) {
			s.Addons = map[string]json.RawMessage{"rules": raw("false")}
			s.Plan = map[string]json.RawMessage{"rules": raw("true")}
		}, true},
		{"invalid top layer denies, no fall through", func(s *entitlements.Snapshot) {
			s.Plan = map[string]json.RawMessage{"rules": raw("true")}
			s.Overrides = []entitlements.Override{{Key: "rules", Value: raw(`"yes"`)}}
		}, false},
		{"no plan row denies everything", func(s *entitlements.Snapshot) {
			s.PlanKey = ""
			s.Plan = map[string]json.RawMessage{"rules": raw("true")}
		}, false},
		{"default true without plan row of key", func(s *entitlements.Snapshot) {
			s.Features[0].Default = raw("true")
		}, true},
	}
	for _, c := range cases {
		e, _, _, _ := newEngine(t, c.mut)
		if got := e.Has(context.Background(), ws, "rules"); got != c.want {
			t.Errorf("%s: Has = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestUnknownAndWrongKindDeny(t *testing.T) {
	e, _, _, _ := newEngine(t, func(s *entitlements.Snapshot) {
		s.Plan = map[string]json.RawMessage{"members.max": raw("5"), "rules": raw("true")}
	})
	ctx := context.Background()
	if e.Has(ctx, ws, "nope") || e.Check(ctx, ws, "nope") == nil {
		t.Fatal("unknown key must deny")
	}
	if e.Has(ctx, ws, "members.max") {
		t.Fatal("Has on a limit key must deny")
	}
	if n, limited := e.Limit(ctx, ws, "rules"); n != 0 || !limited {
		t.Fatalf("Limit on a boolean key = %d,%v want 0,true", n, limited)
	}
	if n, limited := e.Limit(ctx, ws, "nope"); n != 0 || !limited {
		t.Fatalf("unknown limit = %d,%v", n, limited)
	}
	if e.Has(ctx, [16]byte{}, "rules") {
		t.Fatal("nil workspace must deny")
	}
}

func TestLimitsAndEnum(t *testing.T) {
	e, _, _, _ := newEngine(t, func(s *entitlements.Snapshot) {
		s.Plan = map[string]json.RawMessage{"members.max": raw("5"), "rules.runs_per_month": raw("null"), "support.level": raw(`"priority"`)}
	})
	ctx := context.Background()
	if n, l := e.Limit(ctx, ws, "members.max"); n != 5 || !l {
		t.Fatalf("limit = %d,%v", n, l)
	}
	if _, l := e.Limit(ctx, ws, "rules.runs_per_month"); l {
		t.Fatal("null must be unlimited")
	}
	if v, ok := e.Enum(ctx, ws, "support.level"); !ok || v != "priority" {
		t.Fatalf("enum = %q,%v", v, ok)
	}
	if err := e.CheckLimit(ctx, ws, "members.max", 4, 1); err != nil {
		t.Fatalf("4+1 of 5: %v", err)
	}
	if err := e.CheckLimit(ctx, ws, "members.max", 5, 1); err == nil {
		t.Fatal("5+1 of 5 must deny")
	}
	if err := e.CheckLimit(ctx, ws, "members.max", 1<<62, 1<<62+1<<61); err == nil {
		t.Fatal("overflow must deny")
	}
	if err := e.CheckLimit(ctx, ws, "members.max", -1, 0); err == nil {
		t.Fatal("negative current must deny")
	}
	var re *entitlements.RequiredError
	err := e.CheckLimit(ctx, ws, "members.max", 5, 1)
	if !errors.As(err, &re) || re.Feature != "members.max" || re.Limit != 5 || re.Used != 5 || !re.HasLimit {
		t.Fatalf("extensions not carried: %#v", err)
	}
}

func TestBadLimitValuesFailClosed(t *testing.T) {
	for _, v := range []string{`"7"`, "-1", "1.5", "true", "1e300", `{}`} {
		e, _, _, _ := newEngine(t, func(s *entitlements.Snapshot) { s.Plan = map[string]json.RawMessage{"members.max": raw(v)} })
		if n, l := e.Limit(context.Background(), ws, "members.max"); n != 0 || !l {
			t.Errorf("%s -> %d,%v want 0,true", v, n, l)
		}
	}
}

package entitlements_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
)

func TestPrecedenceBoolean(t *testing.T) {
	past, future := t0.Add(-time.Hour), t0.Add(time.Hour)
	p := func(v string) map[string]json.RawMessage { return map[string]json.RawMessage{"rules": raw(v)} }
	cases := []struct {
		name string
		mut  func(*pe.Snapshot)
		want bool
		src  string
	}{
		{"default only", nil, false, "default"},
		{"plan over default", func(s *pe.Snapshot) { s.Plan = p("true") }, true, "plan"},
		{"licence over plan", func(s *pe.Snapshot) { s.Plan, s.License = p("false"), p("true") }, true, "licence"},
		{"licence false over plan true", func(s *pe.Snapshot) { s.Plan, s.License = p("true"), p("false") }, false, "licence"},
		{"override over licence and plan", func(s *pe.Snapshot) {
			s.Plan, s.License = p("true"), p("true")
			s.Overrides = []pe.Override{{Key: "rules", Value: raw("false")}}
		}, false, "override"},
		{"expired override ignored", func(s *pe.Snapshot) {
			s.Plan = p("true")
			s.Overrides = []pe.Override{{Key: "rules", Value: raw("false"), ExpiresAt: &past}}
		}, true, "plan"},
		{"future override applies", func(s *pe.Snapshot) {
			s.Overrides = []pe.Override{{Key: "rules", Value: raw("true"), ExpiresAt: &future}}
		}, true, "override"},
		{"add-on raises a false plan", func(s *pe.Snapshot) { s.Plan, s.Addons = p("false"), p("true") }, true, "addon"},
		{"add-on never lowers", func(s *pe.Snapshot) { s.Plan, s.Addons = p("true"), p("false") }, true, "plan"},
		{"override beats add-on", func(s *pe.Snapshot) {
			s.Addons = p("true")
			s.Overrides = []pe.Override{{Key: "rules", Value: raw("false")}}
		}, false, "override"},
		{"malformed top layer denies without fall through", func(s *pe.Snapshot) {
			s.Plan = p("true")
			s.Overrides = []pe.Override{{Key: "rules", Value: raw(`"yes"`)}}
		}, false, "override"},
		{"null is not a boolean", func(s *pe.Snapshot) { s.Plan = p("null") }, false, "plan"},
		{"no plan denies every key", func(s *pe.Snapshot) { s.PlanKey, s.Plan = "", p("true") }, false, "default"},
	}
	for _, c := range cases {
		s, _, _ := newSvc(t, c.mut)
		if got := s.Has(context.Background(), ws, "rules"); got != c.want {
			t.Errorf("%s: Has = %v, want %v", c.name, got, c.want)
		}
		eff, err := s.Effective(context.Background(), ws)
		if err != nil || eff["rules"].Source != c.src {
			t.Errorf("%s: source = %q (err %v), want %q", c.name, eff["rules"].Source, err, c.src)
		}
	}
}

func TestAliasResolvesToCanonical(t *testing.T) {
	s, _, cnt := newSvc(t, func(sn *pe.Snapshot) {
		sn.Plan = map[string]json.RawMessage{"sla": raw("false")}
		sn.Overrides = []pe.Override{{Key: "feature.sla", Value: raw("true")}}
	})
	ctx := context.Background()
	if !s.Has(ctx, ws, "feature.sla") || !s.Has(ctx, ws, "sla") {
		t.Fatal("alias override must grant the canonical key under both spellings")
	}
	eff, _ := s.Effective(ctx, ws)
	if _, ok := eff["feature.sla"]; ok || eff["sla"].Source != "override" {
		t.Fatalf("Effective lists canonical keys only: %#v", eff["sla"])
	}
	if cnt.n["entitlement_unknown_key_total"] != 0 {
		t.Fatal("an alias is not an unknown key")
	}
}

func TestAliasAmbiguityAndCanonicalWin(t *testing.T) {
	s, _, _ := newSvc(t, func(sn *pe.Snapshot) {
		sn.Features = append(sn.Features,
			pe.Feature{Key: "a", Kind: "boolean", Default: raw("true"), Aliases: []string{"dup", "rules"}},
			pe.Feature{Key: "b", Kind: "boolean", Default: raw("true"), Aliases: []string{"dup"}})
	})
	ctx := context.Background()
	if s.Has(ctx, ws, "dup") {
		t.Fatal("an alias claimed by two features must deny")
	}
	if s.Has(ctx, ws, "rules") {
		t.Fatal("a canonical key wins over an alias of another feature")
	}
}

func TestFailClosed(t *testing.T) {
	ctx := context.Background()
	s, src, cnt := newSvc(t, func(sn *pe.Snapshot) {
		sn.Plan = map[string]json.RawMessage{"rules": raw("true"), "teams.max": raw("9")}
	})
	if s.Has(ctx, ws, "nope") || cnt.n["entitlement_unknown_key_total"] != 1 {
		t.Fatal("unknown key must deny and count")
	}
	if s.Has(ctx, ws, "teams.max") {
		t.Fatal("Has on a limit key must deny")
	}
	if _, err := s.Limit(ctx, ws, "rules"); err == nil {
		t.Fatal("Limit on a boolean key must fail")
	}
	if _, err := s.Enum(ctx, ws, "nope"); err == nil {
		t.Fatal("Enum on an unknown key must fail")
	}
	if s.Has(ctx, [16]byte{}, "rules") {
		t.Fatal("nil workspace must deny")
	}
	src.err = errDown
	if s.Has(ctx, ws, "rules") {
		t.Fatal("store error must deny")
	}
	for name, err := range map[string]error{
		"Require":      s.Require(ctx, ws, "rules"),
		"RequireLimit": s.RequireLimit(ctx, ws, "teams.max", 0, 1),
	} {
		if err == nil {
			t.Fatalf("%s must fail on a store error", name)
		}
	}
	if _, err := s.Limit(ctx, ws, "teams.max"); err == nil {
		t.Fatal("Limit on a store error must be an error, never unlimited")
	}
}

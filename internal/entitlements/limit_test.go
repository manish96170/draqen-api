package entitlements_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/entitlements"
	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
)

func lim(v string, layer string) func(*pe.Snapshot) {
	return func(s *pe.Snapshot) {
		m := map[string]json.RawMessage{"teams.max": raw(v)}
		if layer == "override" {
			s.Overrides = []pe.Override{{Key: "teams.max", Value: raw(v)}}
			return
		}
		s.Plan = m
	}
}

func TestLimitValues(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*pe.Snapshot)
		want entitlements.Limit
	}{
		{"null is unlimited", lim("null", "plan"), entitlements.Limit{Unlimited: true}},
		{"number", lim("250", "plan"), entitlements.Limit{Value: 250}},
		{"zero is a cap of zero", lim("0", "plan"), entitlements.Limit{Value: 0}},
		{"default zero without a plan row", nil, entitlements.Limit{Value: 0}},
		{"override null beats a plan cap", func(s *pe.Snapshot) {
			lim("5", "plan")(s)
			lim("null", "override")(s)
		}, entitlements.Limit{Unlimited: true}},
		{"negative denies", lim("-1", "plan"), entitlements.Limit{Value: 0}},
		{"fraction denies", lim("1.5", "plan"), entitlements.Limit{Value: 0}},
		{"string denies", lim(`"9"`, "plan"), entitlements.Limit{Value: 0}},
		{"malformed top layer is not unlimited", func(s *pe.Snapshot) {
			lim("null", "plan")(s)
			lim("true", "override")(s)
		}, entitlements.Limit{Value: 0}},
	}
	for _, c := range cases {
		s, _, _ := newSvc(t, c.mut)
		got, err := s.Limit(context.Background(), ws, "teams.max")
		if err != nil || got != c.want {
			t.Errorf("%s: Limit = %+v, %v want %+v", c.name, got, err, c.want)
		}
	}
}

func TestNullLimitNeverDenies(t *testing.T) {
	s, _, _ := newSvc(t, func(sn *pe.Snapshot) {
		sn.Plan = map[string]json.RawMessage{"test.unbounded": raw("null")}
	})
	for _, used := range []int64{0, 250, 1 << 50} {
		if err := s.RequireLimit(context.Background(), ws, "test.unbounded", used, 1000); err != nil {
			t.Fatalf("null limit denied at used %d: %v", used, err)
		}
	}
	if err := s.RequireLimit(context.Background(), ws, "test.unbounded", -1, 1); err == nil {
		t.Fatal("a negative operand denies even for an unlimited key")
	}
	s2, _, _ := newSvc(t, nil)
	if err := s2.RequireLimit(context.Background(), ws, "test.unbounded", 0, 1); err == nil {
		t.Fatal("a missing plan value takes the registry default 0, not unlimited")
	}
}

func TestRequireLimitBoundary(t *testing.T) {
	s, _, _ := newSvc(t, lim("2", "plan"))
	ctx := context.Background()
	cases := []struct {
		used, add int64
		deny      bool
	}{{0, 2, false}, {1, 1, false}, {2, 0, false}, {2, 1, true}, {3, 0, true}, {-1, 1, true}, {1, -1, true}, {1<<63 - 1, 1, true}}
	for _, c := range cases {
		err := s.RequireLimit(ctx, ws, "teams.max", c.used, c.add)
		if (err != nil) != c.deny {
			t.Errorf("used %d add %d: err %v, deny want %v", c.used, c.add, err, c.deny)
		}
	}
	var ee *entitlements.EntitlementError
	err := s.RequireLimit(ctx, ws, "teams.max", 2, 1)
	if !errors.As(err, &ee) || ee.Kind != "limit" || *ee.Limit != 2 || *ee.Used != 2 || ee.RequiredPlan != "pro" {
		t.Fatalf("limit denial = %#v", ee)
	}
}

func TestQuotaKindAndEnum(t *testing.T) {
	s, _, _ := newSvc(t, func(sn *pe.Snapshot) {
		sn.Plan = map[string]json.RawMessage{"rules.runs": raw("3"), "support.level": raw(`"priority"`)}
	})
	var ee *entitlements.EntitlementError
	if err := s.RequireLimit(context.Background(), ws, "rules.runs", 3, 1); !errors.As(err, &ee) || ee.Kind != "quota" {
		t.Fatalf("quota denial = %v", err)
	}
	if v, err := s.Enum(context.Background(), ws, "support.level"); err != nil || v != "priority" {
		t.Fatalf("Enum = %q, %v", v, err)
	}
}

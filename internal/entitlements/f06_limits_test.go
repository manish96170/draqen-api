package entitlements_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/entitlements"
	"github.com/manish96170/draqen-api/internal/fields"
	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
)

// f06Svc resolves a workspace on the given plan with the real registry and plan values parsed from the platform seed.
func f06Svc(t *testing.T, plan string) *entitlements.Service {
	t.Helper()
	m := seedMatrix(t)
	s, _, _ := newSvc(t, func(sn *pe.Snapshot) {
		sn.PlanKey, sn.Features, sn.Plan = plan, seedFeatures(t), m.Values[plan]
	})
	return s
}

// The seed has five plans (free, pro, plus, enterprise, internal); the unit text says four, which counts the public ones only.
// All five are compared: the ceilings must not depend on any plan.
func TestF06ParityAcrossPlans(t *testing.T) {
	ctx := context.Background()
	for _, plan := range planOrder {
		s := f06Svc(t, plan)
		if l, err := s.Limit(ctx, ws, entitlements.F06KeyWorkflowsMax); err != nil || !l.Unlimited {
			t.Errorf("%s: workflows.max = %+v, %v want unlimited", plan, l, err)
		}
		if l, err := s.Limit(ctx, ws, entitlements.F06KeyCustomFieldsMax); err != nil || l.Unlimited || l.Value != entitlements.F06MaxCustomFields {
			t.Errorf("%s: custom_fields.max = %+v, %v want %d", plan, l, err, entitlements.F06MaxCustomFields)
		}
		for _, k := range entitlements.F06AlwaysTrueKeys {
			if err := s.Require(ctx, ws, k); err != nil {
				t.Errorf("%s: %s denied: %v", plan, k, err)
			}
		}
		if _, err := s.Limit(ctx, ws, entitlements.F06KeyGatesMax); !errors.Is(err, entitlements.ErrUnknownKey) {
			t.Errorf("%s: gates.max must not be a registry limit, got %v", plan, err)
		}
	}
}

func TestF06FreeWorkspaceIsNotCapped(t *testing.T) {
	ctx, s := context.Background(), f06Svc(t, "free")
	checks := []struct {
		name      string
		key       string
		used, add int64
	}{
		{"2nd workflow", entitlements.F06KeyWorkflowsMax, 1, 1},
		{"many workflows", entitlements.F06KeyWorkflowsMax, 10000, 1},
		{"30th custom field", entitlements.F06KeyCustomFieldsMax, 29, 1},
		{"200th custom field", entitlements.F06KeyCustomFieldsMax, 199, 1},
	}
	for _, c := range checks {
		if err := s.RequireLimit(ctx, ws, c.key, c.used, c.add); err != nil {
			t.Errorf("%s denied: %v", c.name, err)
		}
	}
	if err := s.Require(ctx, ws, "gates"); err != nil {
		t.Errorf("20 gates need only the gates feature: %v", err)
	}
}

func TestF06CeilingRejectsWithoutUpgrade(t *testing.T) {
	for _, plan := range planOrder {
		err := f06Svc(t, plan).RequireLimit(context.Background(), ws, entitlements.F06KeyCustomFieldsMax, entitlements.F06MaxCustomFields, 1)
		var ee *entitlements.EntitlementError
		if !errors.As(err, &ee) || ee.Kind != entitlements.KindLimit {
			t.Fatalf("%s: 201st field = %v, want a limit denial", plan, err)
		}
		if ee.Upgradable || ee.Status(402) != 403 {
			t.Errorf("%s: the ceiling is plan-independent, no upgrade can fix it: %+v", plan, ee)
		}
	}
}

func TestF06CeilingMatchesTheFieldsService(t *testing.T) {
	if fields.MaxPerWS != entitlements.F06MaxCustomFields || fields.LimitKey != entitlements.F06KeyCustomFieldsMax {
		t.Fatalf("fields ceiling %d/%s drifted from the entitlements constants", fields.MaxPerWS, fields.LimitKey)
	}
}

func TestF06SeedValuesAreIdentical(t *testing.T) {
	m := seedMatrix(t)
	for _, k := range append(append([]string{}, entitlements.F06LimitKeys...), entitlements.F06AlwaysTrueKeys...) {
		var want json.RawMessage
		for _, plan := range planOrder {
			got, ok := m.Values[plan][k]
			if !ok {
				t.Fatalf("%s has no %s row", plan, k)
			}
			if want == nil {
				want = got
			}
			if string(got) != string(want) {
				t.Errorf("%s: %s = %s, free has %s", plan, k, got, want)
			}
		}
	}
}

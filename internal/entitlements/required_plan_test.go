package entitlements_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
)

func allFeatures(t *testing.T) []pe.Feature { t.Helper(); return seedFeatures(t) }

func TestSeedFixtureIsComplete(t *testing.T) {
	fs, m := seedFeatures(t), seedMatrix(t)
	if len(fs) < 100 {
		t.Fatalf("parsed %d registry rows", len(fs))
	}
	for _, f := range fs {
		for _, p := range planOrder {
			if _, ok := m.Values[p][f.Key]; !ok && f.Key != "archive_tiering" {
				t.Errorf("%s has no %s row in the seed", f.Key, p)
			}
		}
	}
}

// Twenty distinct keys of the seed; want is the lowest public plan whose seeded value satisfies the check, "" when none does.
func TestRequiredPlanTwentyDistinctKeys(t *testing.T) {
	cases := []struct {
		key       string
		used, add int64
		want      string
	}{
		{"private_teams", 0, 0, "plus"}, {"sla", 0, 0, "plus"}, {"custom_roles", 0, 0, "plus"}, {"guest_access", 0, 0, "plus"},
		{"customers", 0, 0, "plus"}, {"loops", 0, 0, "enterprise"}, {"docs.collab", 0, 0, "enterprise"}, {"scim", 0, 0, "enterprise"},
		{"time_tracking", 0, 0, "pro"}, {"documents", 0, 0, "pro"}, {"ai", 0, 0, "pro"}, {"audit_log", 0, 0, "plus"},
		{"web_forms", 0, 0, "enterprise"}, {"custom_domain", 0, 0, "plus"}, {"reviews", 0, 0, "pro"},
		{"teams.max", 2, 1, "pro"}, {"issues.max", 250, 1, "pro"}, {"sub_teams.max_depth", 0, 1, "plus"},
		{"upload.max_bytes", 10485760, 1, "pro"}, {"upload.max_bytes", 26214400, 1, ""}, {"rules.per_workspace", 500, 1, ""},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		seen[c.key] = true
	}
	if len(seen) != 20 {
		t.Fatalf("%d distinct keys", len(seen))
	}
	for _, c := range cases {
		s, _, _ := newSvc(t, func(sn *pe.Snapshot) { sn.Features = allFeatures(t); sn.Plan = seedMatrix(t).Values["free"] })
		var err error
		if c.add == 0 {
			err = s.Require(context.Background(), ws, c.key)
		} else {
			err = s.RequireLimit(context.Background(), ws, c.key, c.used, c.add)
		}
		var ee *entitlements.EntitlementError
		if !errors.As(err, &ee) {
			t.Errorf("%s: want denial, got %v", c.key, err)
			continue
		}
		if ee.RequiredPlan != c.want || ee.CurrentPlan != "free" {
			t.Errorf("%s used %d add %d: required %q, want %q", c.key, c.used, c.add, ee.RequiredPlan, c.want)
		}
	}
}

// No cap is ever assumed: a limit seeded null is unlimited on every plan, however large the use.
func TestNullSeededLimitsNeverDeny(t *testing.T) {
	for _, plan := range planOrder {
		s, _, _ := newSvc(t, func(sn *pe.Snapshot) {
			sn.PlanKey, sn.Features, sn.Plan = plan, allFeatures(t), seedMatrix(t).Values[plan]
			sn.Features = append(sn.Features,
				pe.Feature{Key: "seats.max", Kind: "limit", Default: raw("0")},
				pe.Feature{Key: "billing_events.max", Kind: "limit", Default: raw("0")},
				pe.Feature{Key: "workspace_discounts.max", Kind: "limit", Default: raw("0")})
			for _, k := range []string{"seats.max", "billing_events.max", "workspace_discounts.max"} {
				sn.Plan[k] = raw("null")
			}
		})
		for _, k := range []string{"members.max", "seats.max", "billing_events.max", "workspace_discounts.max"} {
			if err := s.RequireLimit(context.Background(), ws, k, 1<<40, 1<<40); err != nil {
				t.Errorf("%s on %s denied: %v", k, plan, err)
			}
			if l, err := s.Limit(context.Background(), ws, k); err != nil || !l.Unlimited {
				t.Errorf("%s on %s = %+v, %v", k, plan, l, err)
			}
		}
	}
}

func TestRequiredPlanSkipsNonPublicAndMatrixError(t *testing.T) {
	s, _, _ := newSvc(t, func(sn *pe.Snapshot) { sn.Features = allFeatures(t) })
	var ee *entitlements.EntitlementError
	_ = errors.As(s.Require(context.Background(), ws, "loops"), &ee)
	if ee == nil || ee.RequiredPlan != "enterprise" || !ee.Upgradable {
		t.Fatalf("loops = %#v", ee)
	}
	m := &fakeMatrix{err: errDown}
	s2, _ := entitlements.New(entitlements.Deps{Source: &fakeSource{snap: pe.Snapshot{PlanKey: "free", Features: allFeatures(t)}}, Matrix: m, Clock: clock.Fake(t0)})
	if err := s2.Require(context.Background(), ws, "loops"); !errors.Is(err, entitlements.ErrUnavailable) {
		t.Fatalf("an unreadable matrix must fail closed with ErrUnavailable: %v", err)
	}
	if s2.Has(context.Background(), ws, "core") {
		t.Fatal("an unreadable matrix denies Has")
	}
}

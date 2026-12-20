package entitlements_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
)

func allFeatures() []pe.Feature {
	var fs []pe.Feature
	for k, v := range seedRows {
		kind := "boolean"
		if v[0] != "true" && v[0] != "false" {
			kind = "limit"
		}
		fs = append(fs, pe.Feature{Key: k, Kind: kind, Default: raw(map[string]string{"boolean": "false", "limit": "0"}[kind])})
	}
	return fs
}

func TestRequiredPlanTwentyKeys(t *testing.T) {
	cases := []struct {
		key        string
		used, add  int64
		want       string
		wantDenied bool
	}{
		{"private_teams", 0, 0, "plus", true}, {"team_owners", 0, 0, "plus", true}, {"custom_roles", 0, 0, "plus", true},
		{"groups", 0, 0, "plus", true}, {"guest_access", 0, 0, "plus", true}, {"security_levels", 0, 0, "plus", true},
		{"customers", 0, 0, "plus", true}, {"service_desk", 0, 0, "plus", true}, {"sla", 0, 0, "plus", true},
		{"loops", 0, 0, "enterprise", true}, {"docs.collab", 0, 0, "enterprise", true},
		{"teams.max", 2, 1, "pro", true}, {"teams.max", 5, 1, "plus", true},
		{"issues.max", 250, 1, "pro", true}, {"sub_teams.max_depth", 0, 1, "plus", true},
		{"sub_teams.max_depth", 1, 1, "enterprise", true}, {"sub_teams.max_depth", 5, 1, "", true},
		{"upload.max_bytes", 10485760, 1, "pro", true}, {"upload.max_bytes", 26214400, 1, "", true},
		{"members_all_admin", 0, 0, "free", false},
	}
	for _, c := range cases {
		s, _, _ := newSvc(t, func(sn *pe.Snapshot) { sn.Features = allFeatures(); sn.Plan = seedMatrix().Values["free"] })
		var err error
		if c.add == 0 && c.used == 0 {
			err = s.Require(context.Background(), ws, c.key)
		} else {
			err = s.RequireLimit(context.Background(), ws, c.key, c.used, c.add)
		}
		var ee *entitlements.EntitlementError
		if !errors.As(err, &ee) {
			if c.wantDenied {
				t.Errorf("%s: want denial, got %v", c.key, err)
			}
			continue
		}
		if ee.RequiredPlan != c.want || ee.CurrentPlan != "free" {
			t.Errorf("%s used %d add %d: required %q current %q, want %q", c.key, c.used, c.add, ee.RequiredPlan, ee.CurrentPlan, c.want)
		}
	}
}

func TestRequiredPlanSkipsNonPublicAndUnreadable(t *testing.T) {
	s, _, _ := newSvc(t, func(sn *pe.Snapshot) { sn.Features = allFeatures() })
	var ee *entitlements.EntitlementError
	_ = errors.As(s.Require(context.Background(), ws, "loops"), &ee)
	if ee == nil || ee.RequiredPlan != "enterprise" || !ee.Upgradable {
		t.Fatalf("loops = %#v", ee)
	}
	m := &fakeMatrix{err: errDown}
	s2, _ := entitlements.New(entitlements.Deps{Source: &fakeSource{snap: pe.Snapshot{PlanKey: "free", Features: allFeatures()}}, Matrix: m, Clock: clock.Fake(t0)})
	ee = nil
	_ = errors.As(s2.Require(context.Background(), ws, "loops"), &ee)
	if ee == nil || ee.RequiredPlan != "" || ee.Upgradable {
		t.Fatalf("an unreadable matrix still denies, without a plan: %#v", ee)
	}
}

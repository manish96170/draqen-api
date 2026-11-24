//go:build dbtest

package entitlements_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

type fakeLicense struct {
	st  entitlements.LicenseState
	err error
}

func (f *fakeLicense) License(context.Context, uuid.UUID, uuid.UUID) (entitlements.LicenseState, error) {
	return f.st, f.err
}

type countMetrics struct {
	mu sync.Mutex
	n  map[string]int
}

func (c *countMetrics) Count(_ context.Context, name string, _ float64, d ...obs.Dim) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n == nil {
		c.n = map[string]int{}
	}
	for _, x := range d {
		name += "/" + x.Value
	}
	c.n[name]++
}
func (c *countMetrics) Timing(context.Context, string, time.Duration, ...obs.Dim) {}

func licensed(t *testing.T, r *rig, ws uuid.UUID) {
	t.Helper()
	r.owner(t, ws, fmt.Sprintf(`INSERT INTO workspace_plans (workspace_id, plan_key, status, source, license_id) VALUES ('%s', 'pro', 'active', 'license', gen_random_uuid())`, ws))
}

func TestLicenceBackedPlanFailsClosedToFree(t *testing.T) {
	good := entitlements.LicenseState{Status: "active", ValidUntil: now0.Add(time.Hour)}
	for _, c := range []struct {
		name   string
		src    entitlements.LicenseSource
		reason string
		want   int64
	}{
		{"no verifier", nil, "license_no_verifier", 2},
		{"unreadable", &fakeLicense{err: errors.New("down")}, "license_unreadable", 2},
		{"expired", &fakeLicense{st: entitlements.LicenseState{Status: "active", ValidUntil: now0.Add(-time.Second)}}, "license_expired", 2},
		{"invalid", &fakeLicense{st: entitlements.LicenseState{Status: "invalid", ValidUntil: now0.Add(time.Hour)}}, "license_inactive", 2},
		{"superseded", &fakeLicense{st: entitlements.LicenseState{Status: "superseded", ValidUntil: now0.Add(time.Hour)}}, "license_inactive", 2},
		{"valid", &fakeLicense{st: good}, "", 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := &countMetrics{}
			var opts []entitlements.PgOption
			if c.src != nil {
				opts = append(opts, entitlements.WithLicenses(c.src))
			}
			opts = append(opts, entitlements.WithFallbackHook(func(ctx context.Context, reason string) {
				m.Count(ctx, "fallback", 1, obs.Dim{Key: "r", Value: reason})
			}))
			r := newRigTTL(t, 30*time.Second, opts...)
			licensed(t, r, wsA)
			if n, _ := limit(t, r.eng, wsA, "teams.max"); n != c.want {
				t.Fatalf("teams.max %d, want %d", n, c.want)
			}
			key := "fallback/" + c.reason
			if got := m.n[key]; (c.reason != "") != (got > 0) {
				t.Fatalf("metric %q count %d (all: %v)", key, got, m.n)
			}
		})
	}
}

// F25 RULE-4: the licence expiry is a cache boundary, not a TTL: a paid answer cached 5 s before expiry is gone after it.
func TestLicenceExpiryReadsThroughTheCache(t *testing.T) {
	src := &fakeLicense{st: entitlements.LicenseState{Status: "active", ValidUntil: now0.Add(10 * time.Second)}}
	m := &countMetrics{}
	r := newRigTTL(t, 30*time.Second, entitlements.WithLicenses(src), entitlements.WithFallbackHook(func(ctx context.Context, reason string) {
		m.Count(ctx, "fallback", 1, obs.Dim{Key: "r", Value: reason})
	}))
	licensed(t, r, wsA)
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 5 {
		t.Fatalf("valid licence: %d", n)
	}
	r.clk.Set(now0.Add(15 * time.Second))
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 2 {
		t.Fatalf("expired licence kept paid access from the cache: %d", n)
	}
	if m.n["fallback/license_expired"] == 0 {
		t.Fatalf("no metric: %v", m.n)
	}
}

func TestVerifiedLicenceOverridesApplyAndHostedPlansIgnoreTheVerifier(t *testing.T) {
	src := &fakeLicense{st: entitlements.LicenseState{Status: "active", ValidUntil: now0.Add(time.Hour),
		Features: map[string]json.RawMessage{"teams.max": json.RawMessage(`77`)}}}
	r := newRigTTL(t, 30*time.Second, entitlements.WithLicenses(&fakeLicense{err: errors.New("never asked")}))
	r.plan(t, wsA, "pro", "active", "", "") // source manual: no licence involved
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 5 {
		t.Fatalf("a non-licence plan must not depend on the verifier: %d", n)
	}
	r2 := newRigTTL(t, 30*time.Second, entitlements.WithLicenses(src))
	licensed(t, r2, wsB)
	if n, _ := limit(t, r2.eng, wsB, "teams.max"); n != 77 {
		t.Fatalf("verified licence override: %d", n)
	}
}

func TestLimitCheckedDistinguishesErrorUnlimitedAndLimited(t *testing.T) {
	r := newRigTTL(t, time.Millisecond)
	r.plan(t, wsA, "free", "active", "", "")
	if n, lim, err := r.eng.LimitChecked(bg, wsA, "teams.max"); err != nil || !lim || n != 2 {
		t.Fatalf("limited: %d %v %v", n, lim, err)
	}
	if _, lim, err := r.eng.LimitChecked(bg, wsA, "members.max"); err != nil || lim {
		t.Fatalf("unlimited must be (limited=false, nil): %v %v", lim, err)
	}
	if _, _, err := r.eng.LimitChecked(bg, wsA, "core"); !errors.Is(err, entitlements.ErrUnresolved) {
		t.Fatalf("a non-limit key is an error: %v", err)
	}
	r.fp.failOn = "workspace_plans"
	r.eng.Invalidate(wsA)
	if _, _, err := r.eng.LimitChecked(bg, wsA, "teams.max"); !errors.Is(err, entitlements.ErrUnresolved) {
		t.Fatalf("a read failure must be an error, not (0, true): %v", err)
	}
}

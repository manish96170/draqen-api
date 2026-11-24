//go:build dbtest

package entitlements_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

func at(d time.Duration) string { return now0.Add(d).Format("2006-01-02 15:04:05+00") }

// B05 (F25 RULE-4): a paid plan must stop at its expiry even while the cached snapshot is younger than the TTL, with no invalidation.
func TestExpiryReadsThroughTheCache(t *testing.T) {
	r := newRigTTL(t, 30*time.Second)
	r.plan(t, wsA, "pro", "active", "valid_until", at(10*time.Second))
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 5 {
		t.Fatalf("before expiry %d", n)
	}
	r.clk.Set(now0.Add(15 * time.Second))
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 2 {
		t.Fatalf("after expiry the cached paid value stayed: %d, want free 2", n)
	}
}

func TestTrialEndReadsThroughTheCache(t *testing.T) {
	r := newRigTTL(t, 30*time.Second)
	r.plan(t, wsA, "pro", "trialing", "trial_ends_at", at(10*time.Second))
	_, _ = limit(t, r.eng, wsA, "teams.max")
	r.clk.Set(now0.Add(15 * time.Second))
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 2 {
		t.Fatalf("trial end: %d, want free 2", n)
	}
}

// B04 and the documented setting: grace_days of the row, else the loader default (14), counted from valid_until.
func TestGraceIsBoundedByGraceDays(t *testing.T) {
	r := newRigTTL(t, 30*time.Second)
	day := 24 * time.Hour
	ws3 := uuid.MustParse("0000000c-0000-4000-8000-00000000000c")
	r.plan(t, wsA, "pro", "past_due", "valid_until", at(-2*day))
	r.plan(t, wsB, "pro", "grace", "valid_until", at(-20*day))
	r.plan(t, ws3, "pro", "grace", "valid_until", at(-20*day))
	r.owner(t, ws3, fmt.Sprintf(`UPDATE workspace_plans SET grace_days = 30 WHERE workspace_id = '%s'`, ws3))
	for _, c := range []struct {
		ws   uuid.UUID
		want int64
		why  string
	}{{wsA, 5, "past_due 2 days into the default 14 day grace keeps the plan"}, {wsB, 2, "grace 20 days past a 14 day default is over"}, {ws3, 5, "row grace_days 30 overrides the default"}} {
		if n, _ := limit(t, r.eng, c.ws, "teams.max"); n != c.want {
			t.Errorf("%s: got %d, want %d", c.why, n, c.want)
		}
	}
}

func TestGraceEndsAtTheBoundaryWithoutInvalidation(t *testing.T) {
	r := newRigTTL(t, 30*time.Second)
	r.plan(t, wsA, "pro", "past_due", "valid_until", at(-14*24*time.Hour+10*time.Second))
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 5 {
		t.Fatalf("inside grace %d", n)
	}
	r.clk.Set(now0.Add(15 * time.Second))
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 2 {
		t.Fatalf("grace over: %d", n)
	}
}

func TestCanceledKeepsThePlanUntilCancelEffective(t *testing.T) {
	r := newRigTTL(t, 30*time.Second)
	r.plan(t, wsA, "pro", "canceled", "cancel_effective_at", at(time.Hour))
	r.plan(t, wsB, "pro", "canceled", "cancel_effective_at", at(-time.Hour))
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 5 {
		t.Fatalf("cancel at period end keeps the plan until then: %d", n)
	}
	if n, _ := limit(t, r.eng, wsB, "teams.max"); n != 2 {
		t.Fatalf("after the effective date: %d", n)
	}
}

func TestGraceWithoutAnAnchorIsFree(t *testing.T) {
	r := newRigTTL(t, 30*time.Second)
	r.plan(t, wsA, "pro", "grace", "", "")
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 2 {
		t.Fatalf("grace with no valid_until must not last forever: %d", n)
	}
}

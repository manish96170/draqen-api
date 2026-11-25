//go:build dbtest

package entitlements_test

import (
	"context"
	"fmt"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPlanResolutionFromTheSeededPlans(t *testing.T) {
	r := newRig(t)
	r.plan(t, wsA, "free", "active", "", "")
	r.plan(t, wsB, "pro", "active", "", "")
	if n, lim := limit(t, r.eng, wsA, "teams.max"); n != 2 || !lim {
		t.Fatalf("free teams.max %d %v", n, lim)
	}
	if n, lim := limit(t, r.eng, wsB, "teams.max"); n != 5 || !lim {
		t.Fatalf("pro teams.max %d %v", n, lim)
	}
	if _, lim := limit(t, r.eng, wsA, "members.max"); lim {
		t.Fatal("members.max is unlimited (null) on free")
	}
	if !r.eng.Has(bg, wsA, "core") || r.eng.Has(bg, wsA, "no.such.key") {
		t.Fatal("known key allowed, unknown key denied")
	}
	if n, _ := limit(t, r.eng, wsA, "issues_max"); n != 250 {
		t.Fatalf("alias issues_max resolves to issues.max: %d", n)
	}
}

func TestOverrideBeatsPlanUntilItExpires(t *testing.T) {
	r := newRig(t)
	r.plan(t, wsA, "free", "active", "", "")
	r.owner(t, wsA, fmt.Sprintf(`INSERT INTO workspace_entitlement_overrides (id, workspace_id, feature_key, value, reason, created_by_id, expires_at)
		VALUES (gen_random_uuid(), '%s', 'teams.max', '99', 't', gen_random_uuid(), '2026-11-24 13:00:00+00')`, wsA))
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 99 {
		t.Fatalf("override: %d", n)
	}
	r.clk.Set(now0.Add(2 * time.Hour))
	r.eng.Invalidate(wsA)
	r.eng.Invalidate(wsB)
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 2 {
		t.Fatalf("expired override must fall back to the plan: %d", n)
	}
}

func TestNoPlanRowDeniesEverything(t *testing.T) {
	r := newRig(t)
	if r.eng.Has(bg, wsA, "core") {
		t.Fatal("a workspace without workspace_plans must be denied")
	}
	if n, lim := limit(t, r.eng, wsA, "teams.max"); n != 0 || !lim {
		t.Fatalf("limit must be 0: %d %v", n, lim)
	}
}

func TestLicenceTrialAndGraceExpiry(t *testing.T) {
	r := newRig(t)
	const past = "2026-11-24 11:00:00+00"
	r.plan(t, wsA, "pro", "active", "valid_until", past)
	r.plan(t, wsB, "pro", "grace", "valid_until", past)
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 2 {
		t.Fatalf("an ended period falls back to free: %d", n)
	}
	if n, _ := limit(t, r.eng, wsB, "teams.max"); n != 5 {
		t.Fatalf("grace keeps the plan: %d", n)
	}
	ws3 := uuid.MustParse("0000000c-0000-4000-8000-00000000000c")
	r.plan(t, ws3, "plus", "trialing", "trial_ends_at", past)
	if n, _ := limit(t, r.eng, ws3, "teams.max"); n != 2 {
		t.Fatalf("an ended trial falls back to free: %d", n)
	}
	r.clk.Set(now0.Add(-3 * time.Hour))
	r.eng.Invalidate(wsA)
	r.eng.Invalidate(wsB)
	if n, _ := limit(t, r.eng, wsA, "teams.max"); n != 5 {
		t.Fatalf("before expiry the plan holds: %d", n)
	}
}

func TestWorkspacesAreIsolated(t *testing.T) {
	r := newRig(t)
	r.plan(t, wsA, "free", "active", "", "")
	r.plan(t, wsB, "pro", "active", "", "")
	r.owner(t, wsA, fmt.Sprintf(`INSERT INTO workspace_entitlement_overrides (id, workspace_id, feature_key, value, reason, created_by_id)
		VALUES (gen_random_uuid(), '%s', 'teams.max', '99', 't', gen_random_uuid())`, wsA))
	s, err := r.ld.Load(bg, wsB)
	if err != nil || s.PlanKey != "pro" || len(s.Overrides) != 0 {
		t.Fatalf("B sees %q with %d overrides (%v)", s.PlanKey, len(s.Overrides), err)
	}
	if n, _ := limit(t, r.eng, wsB, "teams.max"); n != 5 {
		t.Fatalf("A's override leaked into B: %d", n)
	}
	tx, _ := r.d.Pool().Begin(bg)
	defer tx.Rollback(bg)
	tx.Exec(bg, `SELECT set_config('app.workspace_id', $1, true)`, wsB.String())
	var n int
	if err := tx.QueryRow(bg, `SELECT count(*) FROM workspace_plans WHERE workspace_id = $1`, wsA).Scan(&n); err != nil || n != 0 {
		t.Fatalf("raw read of A's plan as B: %d %v", n, err)
	}
}

func TestEveryReadErrorDeniesAndNeverFallsBack(t *testing.T) {
	r := newRig(t)
	r.plan(t, wsA, "pro", "active", "", "")
	if !r.eng.Has(bg, wsA, "core") {
		t.Fatal("baseline must allow")
	}
	for _, on := range []string{"feature_registry", "workspace_plans", "plan_entitlements", "workspace_entitlement_overrides"} {
		r.fp.failOn = on
		r.eng.Invalidate(wsA)
		r.eng.Invalidate(wsB)
		if s, err := r.ld.Load(bg, wsA); err == nil || s.PlanKey != "" || len(s.Features) != 0 {
			t.Fatalf("%s: Load must fail with an empty snapshot: %+v %v", on, s, err)
		}
		if r.eng.Has(bg, wsA, "core") || r.eng.Check(bg, wsA, "core") == nil {
			t.Fatalf("%s: a read error must deny", on)
		}
	}
	r.fp.failOn, r.fp.failBegin = "", true
	r.eng.Invalidate(wsA)
	r.eng.Invalidate(wsB)
	if r.eng.Has(bg, wsA, "core") {
		t.Fatal("a failed BeginTx must deny")
	}
	if _, err := r.ld.Load(bg, uuid.Nil); err == nil {
		t.Fatal("nil workspace")
	}
}

func TestLoaderTransactionIsReadOnly(t *testing.T) {
	r := newRig(t)
	r.plan(t, wsA, "free", "active", "", "")
	err := r.fp.WithTx(bg, db.TxOptions{Workspace: wsA, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE workspace_plans SET plan_key = 'pro'`)
		return err
	})
	if err == nil {
		t.Fatal("a read-only transaction must refuse writes")
	}
}

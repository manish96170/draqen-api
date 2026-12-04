package authz_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func withExpiry(a reqctx.Actor, t time.Time) reqctx.Actor {
	a.Credential.ExpiresAt = t
	return a
}

func canReason(t *testing.T, e authz.Authorizer, act reqctx.Actor) authz.Decision {
	t.Helper()
	d, err := e.Can(txCtx(act.UserID, epA), act, "issue.read", authz.Scope{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestExpiredCredentialIsRefused(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	if d := canReason(t, e, withExpiry(act, t0.Add(-time.Hour))); d.Allow || d.Reason != "credential_expired" {
		t.Fatalf("an expired credential must be refused: %+v", d)
	}
	p, err := e.Plan(txCtx(user, epA), withExpiry(act, t0.Add(-time.Second)), "issue.read")
	if err != nil || len(p.Terms()) == 0 {
		t.Fatalf("an expired credential must plan to deny: %v %v", p, err)
	}
}

func TestCredentialExpiryBoundarySecond(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	if d := canReason(t, e, withExpiry(act, t0.Add(time.Nanosecond))); !d.Allow {
		t.Fatalf("expiry one ns ahead must still allow: %+v", d)
	}
	if d := canReason(t, e, withExpiry(act, t0)); d.Allow || d.Reason != "credential_expired" {
		t.Fatalf("expiry exactly now must refuse: %+v", d)
	}
}

func TestZeroExpiryChangesNothing(t *testing.T) {
	w, act := devWorld()
	clk := clock.Fake(t0)
	e := newEngine(t, w, clk, nil)
	clk.Advance(1000 * time.Hour)
	if d := canReason(t, e, act); !d.Allow {
		t.Fatalf("no expiry must allow whatever the age: %+v", d)
	}
}

func TestCachedPlanDeniesExpiredCredentialOnHit(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	if _, err := e.Plan(txCtx(user, epA), act, "issue.read"); err != nil {
		t.Fatal(err)
	}
	loads := w.acLoads
	p, err := e.Plan(txCtx(user, epA), withExpiry(act, t0.Add(-time.Second)), "issue.read")
	if err != nil {
		t.Fatal(err)
	}
	if w.acLoads != loads {
		t.Fatalf("setup: the second call must be a cache hit (loads %d -> %d)", loads, w.acLoads)
	}
	if base := planAt(t, e, act); p == base {
		t.Fatal("an expired credential must not be served the cached plan")
	}
}

func planAt(t *testing.T, e authz.Authorizer, act reqctx.Actor) authz.Plan {
	t.Helper()
	p, err := e.Plan(txCtx(user, epA), act, "issue.read")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlanCacheNeverOutlivesCredentialExpiry(t *testing.T) {
	w, act := devWorld()
	clk := clock.Fake(t0)
	e := newEngine(t, w, clk, nil)
	first := planAt(t, e, withExpiry(act, t0.Add(30*time.Second)))
	renewed := withExpiry(act, t0.Add(time.Hour))
	clk.Advance(29*time.Second + 999*time.Millisecond)
	if planAt(t, e, renewed) != first {
		t.Fatal("an entry one ms before the credential expiry is served")
	}
	clk.Advance(time.Millisecond)
	if planAt(t, e, renewed) == first {
		t.Fatal("an entry at the credential expiry instant must be recompiled")
	}
}

func TestPlanCacheKeepsSixtySecondsWhenCredentialExpiresLater(t *testing.T) {
	w, act := devWorld()
	clk := clock.Fake(t0)
	e := newEngine(t, w, clk, nil)
	late := withExpiry(act, t0.Add(time.Hour))
	first := planAt(t, e, late)
	clk.Advance(59 * time.Second)
	if planAt(t, e, late) != first {
		t.Fatal("a far credential expiry must not shorten the 60 s entry")
	}
	clk.Advance(time.Second)
	if planAt(t, e, late) == first {
		t.Fatal("the 60 s cap still applies")
	}
}

package authz_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestPrivilegedActorsWithExpiredCredentialAreRefused(t *testing.T) {
	w, _ := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	for _, exp := range []time.Time{t0, t0.Add(-time.Hour)} {
		cases := []struct {
			name, atom string
			actor      reqctx.Actor
		}{
			{"system", "issue.read", reqctx.Actor{WorkspaceID: wsID, ActorType: "system", MemberType: "internal"}},
			{"instance", "instance.audit.read", reqctx.Actor{IsInstanceAdmin: true, Credential: reqctx.Credential{Kind: "session"}}},
		}
		for _, c := range cases {
			c.actor.Credential.ExpiresAt = exp
			d, err := e.Can(txCtx(user, epA), c.actor, c.atom, authz.Scope{})
			if err != nil || d.Allow {
				t.Errorf("%s %v: Can must refuse: %+v %v", c.name, exp, d, err)
			}
			p, err := e.Plan(txCtx(user, epA), c.actor, c.atom)
			if err != nil {
				t.Fatal(err)
			}
			if all, deny := p.Trivial(); all || !deny {
				t.Errorf("%s %v: Plan must deny all: all=%v deny=%v", c.name, exp, all, deny)
			}
		}
	}
}

func TestPrivilegedActorsWithZeroOrFutureExpiryStillAllowed(t *testing.T) {
	w, _ := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	for _, exp := range []time.Time{{}, t0.Add(time.Second)} {
		sys := reqctx.Actor{WorkspaceID: wsID, ActorType: "system", MemberType: "internal", Credential: reqctx.Credential{ExpiresAt: exp}}
		adm := reqctx.Actor{IsInstanceAdmin: true, Credential: reqctx.Credential{Kind: "session", ExpiresAt: exp}}
		for atom, a := range map[string]reqctx.Actor{"issue.read": sys, "instance.audit.read": adm} {
			if d, err := e.Can(txCtx(user, epA), a, atom, authz.Scope{}); err != nil || !d.Allow {
				t.Errorf("%s exp=%v must still allow: %+v %v", atom, exp, d, err)
			}
		}
	}
}

func TestShortCredentialDoesNotShapeLongCredentialEntry(t *testing.T) {
	for _, shortFirst := range []bool{false, true} {
		w, a := devWorld()
		clk := clock.Fake(t0)
		e := newEngine(t, w, clk, nil)
		long, short := withExpiry(a, t0.Add(time.Hour)), withExpiry(a, t0.Add(10*time.Second))
		var first, other authz.Plan
		if shortFirst {
			other, first = planAt(t, e, short), planAt(t, e, long)
		} else {
			first, other = planAt(t, e, long), planAt(t, e, short)
		}
		if other == first {
			t.Error("credentials with different expiry must not share one cache entry")
		}
		clk.Advance(10 * time.Second)
		if shortFirst && planAt(t, e, long) != first {
			t.Error("a long credential keeps its own entry after a short one expired")
		}
		if !shortFirst {
			if got := planAt(t, e, long); got != first {
				t.Error("long entry must be unaffected by the short credential")
			}
			if d, deny := planAt(t, e, short).Trivial(); d || !deny {
				t.Error("expired short credential must deny")
			}
		}
	}
}

type advancingEnt struct {
	fakeEnt
	clk     *clock.FakeClock
	advance bool
}

func (e *advancingEnt) Has(_ context.Context, _ uuid.UUID, _ string) bool {
	if e.advance {
		e.clk.Advance(time.Second)
	}
	return true
}

func TestCredentialExpiringDuringCacheHitIsRefused(t *testing.T) {
	w, a := devWorld()
	clk := clock.Fake(t0)
	ent := &advancingEnt{fakeEnt: fakeEnt{w: w}, clk: clk}
	e := newEngine(t, w, clk, func(d *authz.Deps) { d.Entitlements = ent })
	short := withExpiry(a, t0.Add(time.Second))
	planAt(t, e, short)
	ent.advance = true
	if _, deny := planAt(t, e, short).Trivial(); !deny {
		t.Fatalf("cache hit returned allow at the credential boundary (now=%v)", clk.Now())
	}
}

func TestExpiryDecisionReasonIsInClosedList(t *testing.T) {
	w, a := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	if d := canReason(t, e, withExpiry(a, t0)); !slices.Contains(authz.Reasons, d.Reason) {
		t.Fatalf("reason %q not in the closed list %v", d.Reason, authz.Reasons)
	}
}

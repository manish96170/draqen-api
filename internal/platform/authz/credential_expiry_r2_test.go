package authz_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestCredentialExpiringDuringResolutionIsRefused(t *testing.T) {
	for _, kind := range []string{"CanRead", "PlanRead", "CanWrite", "PlanWrite"} {
		t.Run(kind, func(t *testing.T) {
			w, a := devWorld()
			clk := clock.Fake(t0)
			ent := &advancingEnt{fakeEnt: fakeEnt{w: w}, clk: clk, advance: true}
			e := newEngine(t, w, clk, func(d *authz.Deps) { d.Entitlements = ent })
			a = withExpiry(a, t0.Add(time.Second))
			ctx := txCtx(user, epA)
			if kind == "CanWrite" || kind == "PlanWrite" {
				ctx = writeCtx(user, epA)
			}
			if kind[:3] == "Can" {
				d, err := e.Can(ctx, a, "issue.read", authz.Scope{})
				if err != nil || d.Allow {
					t.Errorf("Can allowed at expiry (now=%v): %+v %v", clk.Now(), d, err)
				}
				return
			}
			p, err := e.Plan(ctx, a, "issue.read")
			if err != nil {
				t.Fatal(err)
			}
			if _, deny := p.Trivial(); !deny {
				t.Errorf("Plan not deny-all at expiry (now=%v)", clk.Now())
			}
			ent.advance = false
			if _, deny := planAt(t, e, a).Trivial(); !deny {
				t.Error("a plan resolved at the expiry instant must not have been stored")
			}
		})
	}
}

func TestExpiredCredentialKeepsTransactionAndRealmErrors(t *testing.T) {
	w, a := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	for _, exp := range []time.Time{t0, t0.Add(time.Hour)} {
		foreign := withExpiry(a, exp)
		foreign.WorkspaceID = uuid.New()
		if _, err := e.Can(txCtx(user, epA), foreign, "issue.read", authz.Scope{}); !errors.Is(err, authz.ErrForeignWorkspace) {
			t.Errorf("Can exp=%v: %v, want ErrForeignWorkspace", exp, err)
		}
		if _, err := e.Plan(txCtx(user, epA), foreign, "issue.read"); !errors.Is(err, authz.ErrForeignWorkspace) {
			t.Errorf("Plan exp=%v: %v, want ErrForeignWorkspace", exp, err)
		}
		if _, err := e.Can(context.Background(), withExpiry(a, exp), "issue.read", authz.Scope{}); !errors.Is(err, authz.ErrNoTxContext) {
			t.Errorf("Can exp=%v outside a transaction: %v", exp, err)
		}
	}
}

func TestFarFutureExpiriesDoNotShareAnEntry(t *testing.T) {
	w, a := devWorld()
	clk := clock.Fake(t0)
	e := newEngine(t, w, clk, nil)
	short := t0.Add(10 * time.Second)
	long := time.Unix(short.Unix()+18446744073, int64(short.Nanosecond())+709551616) // short + 2^64 ns
	first := planAt(t, e, withExpiry(a, long))
	if planAt(t, e, withExpiry(a, short)) == first {
		t.Fatal("expiries 2^64 ns apart must not share a key")
	}
	west := short.In(time.FixedZone("west", -7*3600))
	if planAt(t, e, withExpiry(a, short)) != planAt(t, e, withExpiry(a, west)) {
		t.Fatal("the same instant in another zone must share the entry")
	}
}

func TestExpiredCredentialLoadsNothing(t *testing.T) {
	w, a := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	a = withExpiry(a, t0)
	if d, err := e.Can(txCtx(user, epA), a, "issue.read", authz.Scope{}); err != nil || d.Allow {
		t.Fatalf("setup: %+v %v", d, err)
	}
	if _, err := e.Plan(txCtx(user, epA), a, "issue.read"); err != nil {
		t.Fatal(err)
	}
	if w.acLoads != 0 || w.wsLoads != 0 {
		t.Fatalf("an expired credential must be refused before any snapshot load: actor=%d ws=%d", w.acLoads, w.wsLoads)
	}
}

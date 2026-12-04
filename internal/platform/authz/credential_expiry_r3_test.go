package authz_test

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type countClock struct {
	clock.Clock
	n atomic.Int64
}

func (c *countClock) Now() time.Time { t := c.Clock.Now(); c.n.Add(1); return t }

// blockingEnt takes the plan cache lock during compilation (the first entitlement check) and releases it only after the clock has been
// read once more and then moved past the credential expiry, so the insertion blocks across the expiry instant.
type blockingEnt struct {
	fakeEnt
	e     authz.Authorizer
	clk   *countClock
	fake  *clock.FakeClock
	armed bool
}

func (b *blockingEnt) Has(_ context.Context, _ uuid.UUID, _ string) bool {
	if b.armed {
		b.armed = false
		unlock, base := authz.LockCache(b.e), b.clk.n.Load()
		go func() {
			for b.clk.n.Load() <= base {
				runtime.Gosched()
			}
			b.fake.Advance(2 * time.Second)
			unlock()
		}()
	}
	return true
}

func TestCredentialExpiringWhileInsertionBlocksIsRefused(t *testing.T) {
	w, a := devWorld()
	fake := clock.Fake(t0)
	clk := &countClock{Clock: fake}
	ent := &blockingEnt{fakeEnt: fakeEnt{w: w}, clk: clk, fake: fake, armed: true}
	e := newEngine(t, w, clk, func(d *authz.Deps) { d.Entitlements = ent })
	ent.e = e
	p, err := e.Plan(txCtx(user, epA), withExpiry(a, t0.Add(time.Second)), "issue.read")
	if err != nil {
		t.Fatal(err)
	}
	if _, deny := p.Trivial(); !deny {
		t.Fatalf("a plan whose insertion outlasted the credential must be deny-all (now=%v)", fake.Now())
	}
}

func TestInstanceAtomOutsideTransactionKeepsTheGuard(t *testing.T) {
	w, a := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	for _, exp := range []time.Time{{}, t0, t0.Add(time.Hour)} {
		_, err := e.Can(context.Background(), withExpiry(a, exp), "instance.audit.read", authz.Scope{})
		if !errors.Is(err, authz.ErrNoTxContext) {
			t.Errorf("exp=%v: Can outside a transaction = %v, want ErrNoTxContext", exp, err)
		}
		if _, err := e.Plan(context.Background(), withExpiry(a, exp), "instance.audit.read"); !errors.Is(err, authz.ErrNoTxContext) {
			t.Errorf("exp=%v: Plan outside a transaction = %v, want ErrNoTxContext", exp, err)
		}
	}
	adm := reqctx.Actor{IsInstanceAdmin: true, Credential: reqctx.Credential{Kind: "session"}}
	if d, err := e.Can(context.Background(), adm, "instance.audit.read", authz.Scope{}); err != nil || !d.Allow {
		t.Errorf("an instance admin needs no transaction: %+v %v", d, err)
	}
}

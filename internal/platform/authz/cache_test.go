package authz_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func can(t *testing.T, e authz.Authorizer, act reqctx.Actor, ep reqctx.Epochs, atom string) bool {
	t.Helper()
	d, err := e.Can(txCtx(act.UserID, ep), act, atom, authz.Scope{})
	if err != nil {
		t.Fatal(err)
	}
	return d.Allow
}

func TestCacheServedOnlyForEqualPair(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	can(t, e, act, epA, "issue.read")
	can(t, e, act, epA, "issue.update")
	if w.wsLoads != 1 || w.acLoads != 1 {
		t.Fatalf("same pair must be served from cache: ws=%d actor=%d", w.wsLoads, w.acLoads)
	}
	w.actors[user].Epochs.Subject = 8
	can(t, e, act, reqctx.Epochs{Roles: 5, Subject: 8}, "issue.read")
	if w.wsLoads != 1 || w.acLoads != 2 {
		t.Fatalf("subject bump reloads the actor only: ws=%d actor=%d", w.wsLoads, w.acLoads)
	}
	w.ws.RolesEpoch = 6
	can(t, e, act, reqctx.Epochs{Roles: 6, Subject: 8}, "issue.read")
	if w.wsLoads != 2 {
		t.Fatalf("roles bump reloads the workspace: %d", w.wsLoads)
	}
	can(t, e, act, epA, "issue.read")
	if w.wsLoads != 2 || w.acLoads != 3 {
		t.Fatalf("an entry is served to exactly the pair it was loaded for: ws=%d actor=%d", w.wsLoads, w.acLoads)
	}
}

func TestRevocationInSecondTransactionIsEffective(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	if !can(t, e, act, epA, "issue.update") {
		t.Fatal("setup")
	}
	w.actors[user] = actorSnap(user, rView, "internal")
	w.actors[user].Epochs = reqctx.Epochs{Roles: 5, Subject: 8}
	if can(t, e, act, reqctx.Epochs{Roles: 5, Subject: 8}, "issue.update") {
		t.Fatal("revocation committed between two transactions must apply in the second")
	}
}

func TestTTLCapIsSixtySeconds(t *testing.T) {
	w, act := devWorld()
	clk := clock.Fake(t0)
	e := newEngine(t, w, clk, nil)
	can(t, e, act, epA, "issue.read")
	clk.Advance(59 * time.Second)
	can(t, e, act, epA, "issue.read")
	if w.acLoads != 1 {
		t.Fatalf("entry younger than 60 s must be served: %d", w.acLoads)
	}
	clk.Advance(2 * time.Second)
	can(t, e, act, epA, "issue.read")
	if w.acLoads != 2 || w.wsLoads != 2 || authz.MaxTTL != 60*time.Second {
		t.Fatalf("entry older than 60 s must be reloaded: actor=%d ws=%d", w.acLoads, w.wsLoads)
	}
}

func TestInvalidateAndZeroPair(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	can(t, e, act, epA, "issue.read")
	e.InvalidateActor(wsID, user)
	can(t, e, act, epA, "issue.read")
	if w.wsLoads != 1 || w.acLoads != 2 {
		t.Fatalf("InvalidateActor drops the actor entry only: ws=%d actor=%d", w.wsLoads, w.acLoads)
	}
	e.Invalidate(wsID)
	can(t, e, act, epA, "issue.read")
	if w.wsLoads != 2 || w.acLoads != 3 {
		t.Fatalf("Invalidate drops every entry of the workspace: ws=%d actor=%d", w.wsLoads, w.acLoads)
	}
	e.Invalidate(id(2))
	can(t, e, act, epA, "issue.read")
	if w.wsLoads != 2 {
		t.Fatal("Invalidate of another workspace must not drop entries")
	}
	zero := reqctx.Epochs{}
	before := w.acLoads
	can(t, e, act, zero, "issue.read")
	can(t, e, act, zero, "issue.read")
	if w.acLoads != before+2 {
		t.Fatal("an unloaded (zero) pair is never cached")
	}
}

func TestInvalidateDuringLoadIsNotStored(t *testing.T) {
	w, act := devWorld()
	w.block = make(chan struct{})
	e := newEngine(t, w, clock.Fake(t0), nil)
	done := make(chan bool)
	go func() { done <- can(t, e, act, epA, "issue.read") }()
	for {
		w.mu.Lock()
		n := w.wsLoads
		w.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	e.Invalidate(wsID)
	close(w.block)
	if !<-done {
		t.Fatal("the in-flight call still answers")
	}
	can(t, e, act, epA, "issue.read")
	if w.wsLoads != 2 {
		t.Fatalf("a load that raced Invalidate must not be stored: %d loads", w.wsLoads)
	}
}

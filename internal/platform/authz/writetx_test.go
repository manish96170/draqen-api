package authz_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// F00-U66 review B01 and M01. A transaction that can write holds uncommitted access changes; the shared caches are keyed by the pair it STARTED
// with, so anything it loads would be published under a committed key (rolled back later) and its own bump would not be seen.
func writeCtx(user uuid.UUID, ep reqctx.Epochs) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: wsID, User: user, Epochs: ep, Q: fakeQ{}, Writes: true})
}

func canW(t *testing.T, e authz.Authorizer, act reqctx.Actor, atom string) bool {
	t.Helper()
	d, err := e.Can(writeCtx(act.UserID, epA), act, atom, authz.Scope{})
	if err != nil {
		t.Fatal(err)
	}
	return d.Allow
}

// B01: an allow loaded by a writing transaction (before its step-7 bump) and rolled back must not be served to a later transaction of the same pair.
func TestRolledBackAllowOfAWriteTransactionIsNotCached(t *testing.T) {
	w, act := devWorld()
	allow := w.actors[user]
	deny := actorSnap(user, rView, "internal")
	deny.Epochs = epA
	w.actors[user] = deny
	e := newEngine(t, w, clock.Fake(t0), nil)
	w.actors[user] = allow
	if !canW(t, e, act, "issue.update") {
		t.Fatal("the transaction must see its own uncommitted grant")
	}
	w.actors[user] = deny // rolled back: access and bump are gone, the committed pair is still epA
	if can(t, e, act, epA, "issue.update") {
		t.Fatalf("a rolled-back allow reached the shared cache (loads=%d)", w.acLoads)
	}
}

// M01: after an access change and its bump inside one write transaction, the same transaction's next check sees the change, whatever was cached.
func TestWriteTransactionSeesItsOwnRevocation(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	if !can(t, e, act, epA, "issue.update") {
		t.Fatal("setup did not allow")
	}
	w.actors[user] = actorSnap(user, rView, "internal")
	w.actors[user].Epochs = reqctx.Epochs{Roles: 5, Subject: 8}
	if canW(t, e, act, "issue.update") {
		t.Fatalf("the shared allow of the start pair answered a write transaction after its own revocation (loads=%d)", w.acLoads)
	}
	if can(t, e, act, epA, "issue.update") != true {
		t.Fatal("a read-only transaction of the committed pair must still be served from the cache")
	}
}

// A write transaction neither fills nor reads the shared caches (workspace, actor and plan); read-only ones keep caching.
func TestWriteTransactionBypassesEveryCache(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	canW(t, e, act, "issue.update")
	canW(t, e, act, "issue.update")
	if w.acLoads != 2 || w.wsLoads != 2 {
		t.Fatalf("write transactions must load every time: actor %d workspace %d", w.acLoads, w.wsLoads)
	}
	can(t, e, act, epA, "issue.update")
	can(t, e, act, epA, "issue.update")
	if w.acLoads != 3 || w.wsLoads != 3 {
		t.Fatalf("read-only transactions must cache after the write ones stored nothing: actor %d workspace %d", w.acLoads, w.wsLoads)
	}
}

package authz_test

import (
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestOtherActorPairComesFromEpochs(t *testing.T) {
	w, act := devWorld()
	other := id(801)
	w.actors[other].Epochs = reqctx.Epochs{Roles: 5, Subject: 9}
	w.epochs[other] = reqctx.Epochs{Roles: 5, Subject: 9}
	e := newEngine(t, w, clock.Fake(t0), nil)
	o := reqctx.Actor{WorkspaceID: wsID, UserID: other, MemberType: "internal", ActorType: "user", Credential: reqctx.Credential{Kind: "session"}}
	first, second := canAs(t, e, o, "issue.read"), canAs(t, e, o, "issue.read")
	if !first || !second || w.acLoads != 1 {
		t.Fatalf("other member cached under its own pair: %d", w.acLoads)
	}
	w.actors[other] = actorSnap(other, rDev, "internal")
	w.actors[other].Epochs = reqctx.Epochs{Roles: 5, Subject: 10}
	w.epochs[other] = reqctx.Epochs{Roles: 5, Subject: 10}
	if !canAs(t, e, o, "issue.update") || w.acLoads != 2 {
		t.Fatalf("Epochs() change reloads: %d", w.acLoads)
	}
	_ = act
}

// canAs runs in the transaction of the primary user (set_context ran for it), asking about another member.
func canAs(t *testing.T, e authz.Authorizer, o reqctx.Actor, atom string) bool {
	t.Helper()
	d, err := e.Can(txCtx(user, epA), o, atom, authz.Scope{})
	if err != nil {
		t.Fatal(err)
	}
	return d.Allow
}

func TestSnapshotsAreCopiedAndDecisionsDetached(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	d, _ := e.Can(txCtx(user, epA), act, "issue.update", authz.Scope{})
	d.Matched[0].ScopeChain[0] = "tampered"
	d.Matched[0].RoleID = uuid.Nil
	w.actors[user].BaseRoleID = rView
	w.ws.Roles[2].Cells = nil
	d2, _ := e.Can(txCtx(user, epA), act, "issue.update", authz.Scope{})
	if !d2.Allow || d2.Matched[0].ScopeChain[0] == "tampered" || d2.Matched[0].RoleID != rDev {
		t.Fatalf("cached state changed through a returned value or a loader pointer: %+v", d2)
	}
}

func TestConcurrentCanAndInvalidate(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for n := 0; n < 200; n++ {
				if i%4 == 0 {
					e.Invalidate(wsID)
					e.InvalidateActor(wsID, user)
				}
				if !can(t, e, act, epA, "issue.read") {
					t.Error("allow expected")
				}
				if _, err := e.Plan(txCtx(user, epA), act, "issue.read"); err != nil {
					t.Error(err)
				}
			}
		}(i)
	}
	wg.Wait()
}

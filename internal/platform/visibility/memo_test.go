package visibility

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func composeAt(t *testing.T, c Composer, a archetype, q *fakeQ, ep reqctx.Epochs) string {
	t.Helper()
	got, err := c.Compose(txCtx(q, usr(a.n), ep), q, Request{Actor: a.actor(), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List})
	if err != nil {
		t.Fatal(err)
	}
	s, args := toSQL(t, got)
	return s + fmt.Sprint(args)
}

func TestActorContextIsMemoisedPerEpochPair(t *testing.T) {
	w := newWorld(archetypes())
	c, _ := newTestComposer(t, w, "org")
	q, a := &fakeQ{teams: baseTeams()}, arche("developer")
	first := composeAt(t, c, a, q, epA)
	for i := 0; i < 5; i++ {
		composeAt(t, c, a, q, epA)
	}
	if loads(c) != 1 || q.queries != 1 {
		t.Fatalf("one snapshot load and one teams query per epoch pair: %d %d", loads(c), q.queries)
	}
	// authz_epoch bump: the member lost the role; the next transaction carries the new pair and must not see the old context
	epB := reqctx.Epochs{Roles: epA.Roles, Subject: epA.Subject + 1}
	w.actors[usr(a.n)].Epochs, w.actors[usr(a.n)].BaseRoleID, w.epochs[usr(a.n)] = epB, rTeam, epB
	if s := composeAt(t, c, a, q, epB); s == first || loads(c) != 2 {
		t.Fatalf("a bumped epoch must miss the memo: %s", s)
	}
	// roles_epoch bump
	epC := reqctx.Epochs{Roles: epA.Roles + 1, Subject: epB.Subject}
	n := loads(c)
	composeAt(t, c, a, q, epC)
	if loads(c) != n+1 {
		t.Fatal("a roles epoch bump must miss")
	}
}

func TestMemoEndsAtExpiryAndTTL(t *testing.T) {
	as := archetypes()
	as[2].extra = []authz.Assignment{{ID: nid(701), RoleID: rAll, ScopeType: "workspace", Source: "elevation", ExpiresAt: ptr(t0.Add(30 * time.Second))}}
	w := newWorld(as)
	c, clk := newTestComposer(t, w, "org")
	q, a := &fakeQ{teams: baseTeams()}, as[2]
	composeAt(t, c, a, q, epA)
	clk.Advance(29 * time.Second)
	composeAt(t, c, a, q, epA)
	if loads(c) != 1 {
		t.Fatalf("still valid: %d", loads(c))
	}
	clk.Advance(2 * time.Second)
	composeAt(t, c, a, q, epA)
	if loads(c) != 2 {
		t.Fatalf("an elevation that expired must end the entry: %d", loads(c))
	}
	w.actors[usr(a.n)].Assignments = nil
	composeAt(t, c, a, q, epA)
	clk.Advance(memoTTL + time.Second)
	composeAt(t, c, a, q, epA)
	if loads(c) != 4 {
		t.Fatalf("the 60 s cap: %d", loads(c))
	}
}

func ptr(t time.Time) *time.Time { return &t }

func TestZeroEpochsAreNeverCached(t *testing.T) {
	w := newWorld(archetypes())
	c, _ := newTestComposer(t, w, "org")
	q, a := &fakeQ{teams: baseTeams()}, arche("developer")
	composeAt(t, c, a, q, reqctx.Epochs{})
	composeAt(t, c, a, q, reqctx.Epochs{})
	if loads(c) != 2 {
		t.Fatalf("%d", loads(c))
	}
}

func TestInvalidateFencesALoadInFlight(t *testing.T) {
	w := newWorld(archetypes())
	c, _ := newTestComposer(t, w, "org")
	vl := c.(*composer).loader.(*visLoader)
	vl.block, vl.signal = make(chan struct{}), make(chan struct{}, 1)
	q, a := &fakeQ{teams: baseTeams()}, arche("developer")
	done := make(chan struct{})
	go func() { composeAt(t, c, a, q, epA); close(done) }()
	<-vl.signal
	c.(interface {
		Invalidate(uuid.UUID)
		InvalidateActor(uuid.UUID, uuid.UUID)
	}).InvalidateActor(wsID, usr(a.n))
	vl.block <- struct{}{}
	<-done
	vl.mu.Lock()
	vl.block, vl.signal = nil, nil
	vl.mu.Unlock()
	composeAt(t, c, a, q, epA)
	if loads(c) != 2 {
		t.Fatalf("a load that started before the invalidation must not publish: %d", loads(c))
	}
	c.(interface {
		Invalidate(uuid.UUID)
		InvalidateActor(uuid.UUID, uuid.UUID)
	}).Invalidate(wsID)
	composeAt(t, c, a, q, epA)
	if loads(c) != 3 {
		t.Fatal("Invalidate(ws) drops the entry")
	}
}

func TestSecondInstanceSeesTheBumpWithoutAnyClear(t *testing.T) {
	w := newWorld(archetypes())
	c1, _ := newTestComposer(t, w, "org")
	c2, _ := newTestComposer(t, w, "org")
	q, a := &fakeQ{teams: baseTeams()}, arche("developer")
	composeAt(t, c1, a, q, epA)
	composeAt(t, c2, a, q, epA)
	epB := reqctx.Epochs{Roles: epA.Roles, Subject: epA.Subject + 1}
	w.actors[usr(a.n)].Epochs, w.actors[usr(a.n)].BaseRoleID = epB, rNone
	c1.(*composer).InvalidateActor(wsID, usr(a.n)) // only instance 1 was told
	for i, c := range []Composer{c1, c2} {
		if s := composeAt(t, c, a, q, epB); s != "FALSE[]" {
			t.Fatalf("instance %d served a stale context: %s", i+1, s)
		}
	}
}

func TestMemoIsBounded(t *testing.T) {
	var m memo
	snap := &authz.ActorSnapshot{Epochs: reqctx.Epochs{Roles: 1, Subject: 1}}
	for i := 0; i < memoMax+100; i++ {
		m.put(memoKey{wsID, uuid.New(), snap.Epochs}, &ActorContext{Snap: snap}, 0, t0)
	}
	if len(m.m) > memoMax {
		t.Fatal(len(m.m))
	}
}

func loads(c Composer) int { return c.(*composer).loader.(*visLoader).loads }

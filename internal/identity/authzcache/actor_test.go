package authzcache

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestActorSnapshotContent(t *testing.T) {
	r := newRig(t, nil)
	g := id(41)
	exp := t0.Add(time.Hour)
	r.q.with(wsA, func(w *fakeWS) {
		w.users[u2].groups = []uuid.UUID{g}
		w.users[u2].asg = []asgRow{{id: id(51), role: rDev, exp: &exp}, {id: id(52), role: rDev, group: &g}, {id: id(53), role: rDev, exp: ptr(t0.Add(-time.Minute))}}
	})
	s, err := r.l.Actor(r.ctx(wsA), r.q, wsA, u2)
	if err != nil {
		t.Fatal(err)
	}
	if s.MemberType != "internal" || s.Status != "active" || s.UserStatus != "active" || s.BaseRoleID != rDev || s.IsOwner {
		t.Errorf("member fields: %+v", s)
	}
	if s.Epochs.Roles != 5 || s.Epochs.Subject != 1 || len(s.GroupIDs) != 1 || len(s.Assignments) != 2 {
		t.Errorf("epochs %+v groups %v assignments %d (the expired one must be left out)", s.Epochs, s.GroupIDs, len(s.Assignments))
	}
	if own, _ := r.l.Actor(r.ctx(wsA), r.q, wsA, u1); !own.IsOwner {
		t.Error("the member with the owner role as base is not flagged")
	}
}

func ptr[T any](v T) *T { return &v }

func TestActorKeyHasUserAndBothEpochs(t *testing.T) {
	r := newRig(t, nil)
	a, _ := r.l.Actor(r.ctx(wsA), r.q, wsA, u1)
	b, _ := r.l.Actor(r.ctx(wsA), r.q, wsA, u2)
	if a.UserID != u1 || b.UserID != u2 || a.IsOwner == b.IsOwner {
		t.Fatalf("two users share an entry: %v %v", a.UserID, b.UserID)
	}
	_, _ = r.l.Actor(r.ctx(wsA), r.q, wsA, u1)
	if r.q.count("member") != 2 {
		t.Fatalf("member reads %d, want 2", r.q.count("member"))
	}
	r.bump(wsA, 0, 1)
	_, _ = r.l.Actor(r.ctx(wsA), r.q, wsA, u1)
	r.bump(wsA, 1, 0)
	_, _ = r.l.Actor(r.ctx(wsA), r.q, wsA, u1)
	if r.q.count("member") != 4 {
		t.Errorf("member reads %d, want 4: a bump of either epoch must reload", r.q.count("member"))
	}
}

func TestInactiveMembersGetDenySnapshotsThatAreNotCached(t *testing.T) {
	for _, st := range []string{"suspended", "removed", "pending", "placeholder"} {
		r := newRig(t, nil)
		r.q.with(wsA, func(w *fakeWS) { w.users[u1].memberStatus = st })
		for range 2 {
			s, err := r.l.Actor(r.ctx(wsA), r.q, wsA, u1)
			if err != nil || s.Status != st || s.IsOwner || len(s.Assignments) != 0 || s.BaseRoleID != uuid.Nil {
				t.Errorf("%s: %+v %v", st, s, err)
			}
		}
		if r.q.count("member") != 2 || r.q.count("assign") != 0 {
			t.Errorf("%s: member reads %d (want 2), assignment reads %d (want 0)", st, r.q.count("member"), r.q.count("assign"))
		}
	}
}

func TestNonMemberIsDeniedNotCached(t *testing.T) {
	r := newRig(t, nil)
	s, err := r.l.Actor(r.ctx(wsA), r.q, wsA, id(99))
	if err != nil || s.Status != "removed" || s.MemberType == "" || s.UserStatus != "" {
		t.Errorf("%+v %v", s, err)
	}
	if r.l.acC.size() != 0 {
		t.Error("a miss was cached")
	}
}

func TestUserStatusIsReadEveryTime(t *testing.T) {
	r := newRig(t, nil)
	_, _ = r.l.Actor(r.ctx(wsA), r.q, wsA, u1)
	r.q.with(wsA, func(w *fakeWS) { w.users[u1].status = "deactivated" })
	s, _ := r.l.Actor(r.ctx(wsA), r.q, wsA, u1)
	if s.UserStatus != "deactivated" || r.q.count("member") != 1 {
		t.Errorf("user status %q, member reads %d", s.UserStatus, r.q.count("member"))
	}
}

func TestActorEntryEndsWithTheEarliestExpiry(t *testing.T) {
	r := newRig(t, nil)
	r.q.with(wsA, func(w *fakeWS) {
		w.users[u2].asg = []asgRow{{id: id(51), role: rDev, exp: ptr(t0.Add(10 * time.Second))}}
	})
	_, _ = r.l.Actor(r.ctx(wsA), r.q, wsA, u2)
	r.clk.Advance(11 * time.Second)
	s, _ := r.l.Actor(r.ctx(wsA), r.q, wsA, u2)
	if len(s.Assignments) != 0 || r.q.count("member") != 2 {
		t.Errorf("an expired assignment was served from the cache: %d assignments, %d member reads", len(s.Assignments), r.q.count("member"))
	}
}

func TestActorResultIsAPrivateCopy(t *testing.T) {
	r := newRig(t, nil)
	r.q.with(wsA, func(w *fakeWS) { w.users[u2].groups = []uuid.UUID{id(41)} })
	s, _ := r.l.Actor(r.ctx(wsA), r.q, wsA, u2)
	s.GroupIDs[0], s.IsOwner = id(66), true
	again, _ := r.l.Actor(r.ctx(wsA), r.q, wsA, u2)
	if again.GroupIDs[0] != id(41) || again.IsOwner {
		t.Errorf("a caller changed the cached snapshot: %+v", again)
	}
}

func TestActorEpochChecksAndTenant(t *testing.T) {
	r := newRig(t, nil)
	if _, err := r.l.Actor(authzTx(wsA, r.q, 5, 9), r.q, wsA, u1); !errors.Is(err, ErrEpochRewound) {
		t.Errorf("got %v, want ErrEpochRewound", err)
	}
	if _, err := r.l.Actor(r.ctx(wsB), r.q, wsA, u1); !errors.Is(err, ErrTenantMismatch) {
		t.Errorf("got %v, want ErrTenantMismatch", err)
	}
	if _, err := r.l.Actor(r.wctx(wsA), r.q, wsA, u1); err != nil || r.l.acC.size() != 0 {
		t.Errorf("a writing transaction filled the cache: %v", err)
	}
}

func TestEpochsMethod(t *testing.T) {
	r := newRig(t, nil)
	ep, err := r.l.Epochs(r.ctx(wsA), r.q, wsA, u2)
	if err != nil || ep.Roles != 5 || ep.Subject != 1 {
		t.Errorf("%+v %v", ep, err)
	}
	if _, err := r.l.Epochs(r.ctx(wsA), r.q, id(77), u2); !errors.Is(err, ErrTenantMismatch) {
		t.Errorf("got %v", err)
	}
	if _, err := New(Config{}); err == nil {
		t.Error("New without a Clock must fail")
	}
}

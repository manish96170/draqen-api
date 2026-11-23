package events

import (
	"context"
	"testing"
	"time"
)

func TestFromReturnsTheUnitOfTheTransaction(t *testing.T) {
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	if From(r) != u {
		t.Fatal("From must return the begun Unit")
	}
	lazy := &rec{}
	l := From(lazy)
	if From(lazy) != l || l == u {
		t.Fatal("lazy unit must be stable per transaction")
	}
	if err := l.Emit(ctx, evt("issue.created", newID())); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Seal(ctx); err != nil || len(lazy.of("outbox")) != 1 {
		t.Fatal("lazy unit did not write")
	}
	if l.ChangeGroupID() == u.ChangeGroupID() || l.ChangeGroupID() == ([16]byte{}) {
		t.Fatal("change group ids must be fresh per unit")
	}
}

func TestSecondBeginAfterStagingIsRefused(t *testing.T) {
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	first := Begin(ctx, r, UnitOpts{})
	if again := Begin(ctx, r, UnitOpts{}); From(r) != again {
		t.Fatal("an unused Unit may be replaced (new options)")
	}
	_ = From(r).Emit(ctx, evt("issue.created", newID()))
	second := Begin(ctx, r, UnitOpts{})
	if err := second.Emit(ctx, evt("issue.created", newID())); err == nil {
		t.Fatal("a second Unit on a used transaction must refuse")
	}
	_ = first
}

func TestRegistryEntryLeavesOnCommit(t *testing.T) {
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	r.commit(context.Background())
	if From(r) == u {
		t.Fatal("entry must be dropped after commit")
	}
}

func TestChangeGroupIDOption(t *testing.T) {
	ctx := ctxFor(ws1, deps())
	g := newID()
	if Begin(ctx, &rec{}, UnitOpts{ChangeGroupID: g}).ChangeGroupID() != g {
		t.Fatal("ChangeGroupID option ignored")
	}
}

func TestStaleEntriesAreSwept(t *testing.T) {
	ctx := ctxFor(ws1, deps())
	old := make([]*rec, sweepAbove+5)
	reg.Lock()
	for i := range old {
		old[i] = &rec{}
		reg.m[old[i]] = regEntry{&Unit{}, time.Unix(1, 0)}
	}
	reg.Unlock()
	fresh := &rec{}
	Begin(ctx, fresh, UnitOpts{})
	reg.Lock()
	defer reg.Unlock()
	for _, o := range old {
		if _, ok := reg.m[o]; ok {
			t.Fatal("a stale entry survived the sweep")
		}
	}
	if _, ok := reg.m[fresh]; !ok {
		t.Fatal("the new entry must stay")
	}
}

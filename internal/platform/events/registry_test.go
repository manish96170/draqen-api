package events

import (
	"context"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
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

func TestSecondBeginIsRefusedEvenWhenFirstIsUnused(t *testing.T) {
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	first := Begin(ctx, r, UnitOpts{})
	second := Begin(ctx, r, UnitOpts{})
	if second == first || From(r) != first {
		t.Fatal("the first Unit stays the unit of the transaction")
	}
	if err := second.Emit(ctx, evt("issue.created", newID())); err == nil {
		t.Fatal("a second Unit must refuse")
	}
}

func TestConcurrentAcquireYieldsOneUnit(t *testing.T) {
	r := &rec{}
	var wg sync.WaitGroup
	got := make([]*Unit, 64)
	for i := range got {
		wg.Add(1)
		go func() { defer wg.Done(); got[i] = From(r) }()
	}
	wg.Wait()
	for _, u := range got {
		if u != got[0] {
			t.Fatal("concurrent From created several Units")
		}
	}
}

func TestUnitSurvivesLongTransactionsAndMany(t *testing.T) {
	ctx := ctxFor(ws1, deps())
	long := &rec{}
	u := Begin(ctx, long, UnitOpts{})
	for i := 0; i < 1<<12; i++ {
		Begin(ctx, &rec{}, UnitOpts{})
	}
	if From(long) != u {
		t.Fatal("a live Unit must never be evicted")
	}
}

func TestFlushFailureRefusesCommit(t *testing.T) {
	r := &rec{FailOn: "outbox"}
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	if err := u.Emit(ctx, evt("issue.created", newID())); err != nil {
		t.Fatal(err)
	}
	if err := r.RunBeforeCommit(ctx); err == nil {
		t.Fatal("the pre-commit flush must fail when the write fails")
	}
}

func TestPreCommitFlushesImplicitEmit(t *testing.T) {
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	if err := From(r).Emit(ctx, evt("issue.created", newID())); err != nil {
		t.Fatal(err)
	}
	if err := r.RunBeforeCommit(ctx); err != nil || len(r.of("outbox")) != 1 {
		t.Fatalf("pre-commit did not flush: %v", err)
	}
	if err := r.RunBeforeCommit(ctx); err != nil || len(r.of("outbox")) != 1 {
		t.Fatal("a sealed unit must not write twice")
	}
}

type plainTx struct{ db.Tx }

func TestTxWithoutParticipantsIsRefused(t *testing.T) {
	ctx := ctxFor(ws1, deps())
	if err := Begin(ctx, plainTx{}, UnitOpts{}).Emit(ctx, evt("issue.created", newID())); err == nil {
		t.Fatal("a Tx that cannot flush must refuse")
	}
	_ = context.Background
}

func TestChangeGroupIDOption(t *testing.T) {
	ctx := ctxFor(ws1, deps())
	g := newID()
	if Begin(ctx, &rec{}, UnitOpts{ChangeGroupID: g}).ChangeGroupID() != g {
		t.Fatal("ChangeGroupID option ignored")
	}
}

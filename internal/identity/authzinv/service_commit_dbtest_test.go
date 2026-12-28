//go:build dbtest

package authzinv_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity/authzinv"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestManyMutationsOneBumpOneEventOnTheRealStore(t *testing.T) {
	r := newRig(t)
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		return mark(ctx, tx, 25, authzinv.Mark{Reason: "role.updated", Scopes: []authzinv.Scope{authzinv.ScopeWorkspace, authzinv.ScopeUser}, Users: []uuid.UUID{u1, u2}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if e, m, ev, sys := r.count(t, qEpoch, wsA), r.count(t, qMember, wsA), r.count(t, qEvents, wsA), r.count(t, qSys, wsA); e != 1 || m != 1 || ev != 1 || sys != 1 {
		t.Fatalf("roles epoch %d, member epoch %d, events %d, sys rows %d: want 1 each", e, m, ev, sys)
	}
	if err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		return mark(ctx, tx, 3, authzinv.Mark{Reason: "t", Scopes: []authzinv.Scope{authzinv.ScopeWorkspace}})
	}); err != nil {
		t.Fatal(err)
	}
	if e, ev := r.count(t, qEpoch, wsA), r.count(t, qEvents, wsA); e != 2 || ev != 2 {
		t.Errorf("second transaction: epoch %d events %d, want 2 and 2", e, ev)
	}
}

func TestRollbackLeavesNoBumpAndNoEvent(t *testing.T) {
	r := newRig(t)
	boom := errors.New("boom")
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		if err := mark(ctx, tx, 5, authzinv.Mark{Reason: "t", Scopes: []authzinv.Scope{authzinv.ScopeWorkspace}}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if e, ev, sys := r.count(t, qEpoch, wsA), r.count(t, qEvents, wsA), r.count(t, qSys, wsA); e+ev+sys != 0 {
		t.Errorf("epoch %d events %d sys %d after a rollback, want none", e, ev, sys)
	}
}

func TestTenantsAreIsolated(t *testing.T) {
	r := newRig(t)
	for _, ws := range []uuid.UUID{wsA, wsA, wsB} {
		if err := r.tx(ws, func(ctx context.Context, tx db.Tx) error {
			return mark(ctx, tx, 4, authzinv.Mark{Reason: "t", Scopes: []authzinv.Scope{authzinv.ScopeWorkspace}})
		}); err != nil {
			t.Fatal(err)
		}
	}
	if a, b := r.count(t, qEpoch, wsA), r.count(t, qEpoch, wsB); a != 2 || b != 1 {
		t.Errorf("epochs A %d B %d, want 2 and 1", a, b)
	}
	if a, b := r.count(t, qEvents, wsA), r.count(t, qEvents, wsB); a != 2 || b != 1 {
		t.Errorf("events A %d B %d, want 2 and 1", a, b)
	}
}

func TestConcurrentTransactionsOnOneWorkspace(t *testing.T) {
	r := newRig(t)
	const n = 12
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
				return mark(ctx, tx, 3, authzinv.Mark{Reason: "t", Scopes: []authzinv.Scope{authzinv.ScopeWorkspace, authzinv.ScopeUser}, Users: []uuid.UUID{u2, u1}})
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if e, m, ev := r.count(t, qEpoch, wsA), r.count(t, qMember, wsA), r.count(t, qEvents, wsA); e != n || m != n || ev != n {
		t.Errorf("epoch %d member %d events %d, want %d each (one per transaction)", e, m, ev, n)
	}
}

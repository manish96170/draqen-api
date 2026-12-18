//go:build dbtest

package cycles_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Acceptance of F11-02: 100 concurrent creates of one team, on disjoint spans, take the numbers 1 to 100 exactly once.
func TestRULE_3_HundredConcurrentCreatesGetUniqueNumbers(t *testing.T) {
	r := newRig(t, "g")
	svc, _ := r.service(t)
	ctx := r.actorCtx()
	var wg sync.WaitGroup
	nums, errs := make([]int, 100), make([]error, 100)
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := r.create(ctx, svc, r.team, 100+i*10, 7)
			nums[i], errs[i] = c.Number, err
		}()
	}
	wg.Wait()
	seen := map[int]bool{}
	for i := range nums {
		if errs[i] != nil {
			t.Fatalf("create %d: %v", i, errs[i])
		}
		if seen[nums[i]] || nums[i] < 1 || nums[i] > 100 {
			t.Fatalf("number %d twice or out of range", nums[i])
		}
		seen[nums[i]] = true
	}
}

// Concurrent creates of the same span: exactly one wins, the others are cycle_overlap naming the winner.
func TestRULE_3_ConcurrentOverlapsAreRejected(t *testing.T) {
	r := newRig(t, "h")
	svc, _ := r.service(t)
	ctx := r.actorCtx()
	var wg sync.WaitGroup
	errs := make([]error, 30)
	ids := make([]uuid.UUID, 30)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := r.create(ctx, svc, r.team, 200, 7)
			errs[i], ids[i] = err, c.ID
		}()
	}
	wg.Wait()
	wins, winner := 0, uuid.Nil
	for i, err := range errs {
		if err == nil {
			wins, winner = wins+1, ids[i]
		}
	}
	if wins != 1 {
		t.Fatalf("%d creates won, want exactly 1", wins)
	}
	for _, err := range errs {
		var oe *cycles.OverlapError
		if err != nil && (!errors.As(err, &oe) || oe.ConflictingID != winner) {
			t.Fatalf("loser: %v (winner %s)", err, winner)
		}
	}
}

func TestRULE_3_CooldownBlocksTheNextCycleInTheDatabase(t *testing.T) {
	r := newRig(t, "i")
	svc, _ := r.service(t)
	ctx := r.actorCtx()
	var first cycles.Result
	err := r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) (err error) {
		first, err = svc.Create(ctx, tx, cycles.CreateInput{TeamID: r.team, StartsAt: dd(100), EndsAt: dd(107), CooldownEndsAt: ptr(dd(110))})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.create(ctx, svc, r.team, 108, 7); !errors.Is(err, cycles.ErrOverlap) {
		t.Fatalf("starts inside the cooldown: %v", err)
	}
	if c, err := r.create(ctx, svc, r.team, 110, 7); err != nil || c.Number != 2 {
		t.Fatalf("starts at the cooldown end: %v %+v", err, c)
	}
	// the constraint is the backstop for a writer that skips the service
	err = r.h.WithTx(r.ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := r.store.Insert(ctx, tx, cycles.NewCycle{ID: uuid.New(), WorkspaceID: r.ws, TeamID: r.team, Number: 9, StartsAt: dd(101), EndsAt: dd(103), CooldownEndsAt: dd(103)})
		return err
	})
	if !errors.Is(err, cycles.ErrOverlap) {
		t.Fatalf("raw insert: %v (first %s)", err, first.Cycle.ID)
	}
}

func TestInsertNumberedKeepsTheTransactionUsableAfterATakenNumber(t *testing.T) {
	r := newRig(t, "j")
	r.insert(t, r.team, 1, 0, 7, 1)
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		nc := cycles.NewCycle{ID: uuid.New(), WorkspaceID: r.ws, TeamID: r.team, Number: 1, StartsAt: dd(50), EndsAt: dd(52), CooldownEndsAt: dd(52)}
		if _, err := r.store.InsertNumbered(ctx, q, nc); !errors.Is(err, cycles.ErrNumberTaken) {
			t.Fatalf("taken: %v", err)
		}
		n, err := r.store.NextNumber(ctx, q, r.ws, r.team)
		if err != nil || n != 2 {
			t.Fatalf("transaction after the failure: %d %v", n, err)
		}
		nc.Number = n
		if c, err := r.store.InsertNumbered(ctx, q, nc); err != nil || c.Number != 2 {
			t.Fatalf("retry: %v", err)
		}
		return nil
	})
}

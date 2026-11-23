//go:build dbtest

package idempotency_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

// fenced is the context the middleware hands to the handler of a claim.
func (e *pgEnv) fenced(c idempotency.Claim) context.Context {
	f, ok := idempotency.FenceOf(e.store, c)
	if !ok {
		panic("the Postgres store must fence")
	}
	return db.WithTxFence(bg, f)
}

// business is an ordinary, non-batch keyed mutation: one effect in one transaction, with no idempotency call of its own.
func (e *pgEnv) business(ctx context.Context, who string, mid func()) error {
	return e.db.WithTx(ctx, db.TxOptions{Workspace: e.ws}, func(ctx context.Context, tx db.Tx) error {
		if mid != nil {
			mid()
		}
		_, err := tx.Exec(ctx, "INSERT INTO effects VALUES ($1, 0, $2)", e.ws, who)
		return err
	})
}

func TestPGStalledOriginalCannotWriteAfterTakeover(t *testing.T) {
	env := startPG(t, 5*time.Second)
	k := env.key("stalled")
	old := env.begin(t, k, "h")
	env.fake.Advance(6 * time.Second)
	nw := env.begin(t, k, "h")
	if err := env.business(env.fenced(nw.Claim), "new", nil); err != nil {
		t.Fatal(err)
	}
	if err := env.business(env.fenced(old.Claim), "old", nil); !errors.Is(err, idempotency.ErrClaimLost) {
		t.Fatalf("a stale owner's transaction must abort with ErrClaimLost, got %v", err)
	}
	if env.effects(t) != 1 {
		t.Fatalf("one logical effect, got %d", env.effects(t))
	}
	if !errors.Is(env.store.Complete(bg, old.Claim, idempotency.Stored{Status: 200}), idempotency.ErrClaimLost) {
		t.Fatal("stale Complete")
	}
	if err := env.store.Complete(bg, nw.Claim, idempotency.Stored{Status: 201}); err != nil {
		t.Fatal(err)
	}
}

// The original is inside its business transaction (fence passed) when the lease runs out: the takeover must wait it out, never run in parallel.
func TestPGOriginalStalledInsideTransactionBlocksTakeoverThenIsNeverRerun(t *testing.T) {
	env := startPG(t, 5*time.Second)
	k := env.key("inside")
	old := env.begin(t, k, "h")
	err := env.business(env.fenced(old.Claim), "old", func() {
		env.fake.Advance(6 * time.Second)
		if _, err := env.store.Begin(bg, k, []byte("h")); codeOf(err) != apperr.CodeRequestInProgress {
			t.Errorf("takeover against an open business transaction: %v", err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.Begin(bg, k, []byte("h")); codeOf(err) != apperr.CodeReplayUnavailable || env.effects(t) != 1 {
		t.Fatalf("the committed effect must never run twice: %v effects %d", err, env.effects(t))
	}
}

// B05: the owner dies after the business commit and before Complete. The mark committed with the effect, so no retry repeats it.
func TestPGCrashAfterCommitBeforeCompleteNeverDuplicates(t *testing.T) {
	env := startPG(t, 5*time.Second)
	k := env.key("crash-window")
	owner := env.begin(t, k, "h")
	if err := env.business(env.fenced(owner.Claim), "x", nil); err != nil {
		t.Fatal(err)
	}
	if err := env.store.Release(bg, owner.Claim); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		env.fake.Advance(6 * time.Second)
		if _, err := env.store.Begin(bg, k, []byte("h")); codeOf(err) != apperr.CodeReplayUnavailable {
			t.Fatalf("retry %d: %v", i, err)
		}
	}
	if env.effects(t) != 1 {
		t.Fatalf("effects %d", env.effects(t))
	}
}

func TestPGRolledBackBusinessTransactionLeavesTheKeyFree(t *testing.T) {
	env := startPG(t, 5*time.Second)
	k := env.key("rolled-back")
	owner := env.begin(t, k, "h")
	boom := errors.New("boom")
	err := env.db.WithTx(env.fenced(owner.Claim), db.TxOptions{Workspace: env.ws}, func(context.Context, db.Tx) error { return boom })
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if err := env.store.Release(bg, owner.Claim); err != nil {
		t.Fatal(err)
	}
	if h := env.begin(t, k, "h"); h.Replay != nil {
		t.Fatal("a rolled-back mutation must leave the key free to retry")
	}
}

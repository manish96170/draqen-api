package testkit

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

// runChunk simulates one batch chunk transaction: a business effect and the checkpoint commit together or not at all.
func runChunk(s *Idempotency, d *DB, c idempotency.Claim, i int, effects *[]int) error {
	return d.WithTx(ctx, db.TxOptions{}, func(cx context.Context, tx db.Tx) error {
		if err := s.Checkpoint(cx, tx, c, i, []byte{byte(i)}); err != nil {
			return err
		}
		tx.(*Tx).Stage(func() (func(), error) {
			*effects = append(*effects, i)
			return func() { *effects = (*effects)[:len(*effects)-1] }, nil
		})
		return nil
	})
}

// TestIdempotencyOwnerDiesAfterEveryChunk kills the owner (no Release, no Complete) after k committed chunks, k = 0..3, and checks that the
// takeover resumes after exactly those chunks: every chunk's effect runs exactly once.
func TestIdempotencyOwnerDiesAfterEveryChunk(t *testing.T) {
	const chunks = 3
	for dead := 0; dead <= chunks; dead++ {
		t.Run(fmt.Sprint("dead_after_", dead), func(t *testing.T) {
			clk := NewClock(time.Unix(1000, 0))
			s, d, k := &Idempotency{Clock: clk, Lease: 10 * time.Second}, &DB{}, key(credA, "batch")
			var effects []int
			owner := begin(t, s, k, "h")
			for i := 0; i < dead; i++ {
				if err := runChunk(s, d, owner.Claim, i, &effects); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.Begin(ctx, k, []byte("h")); code(t, err) != "request_in_progress" {
				t.Fatal("a live lease must answer request_in_progress")
			}
			clk.Advance(11 * time.Second)
			next := begin(t, s, k, "h")
			if len(next.Checkpoints) != dead || next.Claim.Gen != 2 {
				t.Fatalf("takeover: %d checkpoints gen %d", len(next.Checkpoints), next.Claim.Gen)
			}
			for i := len(next.Checkpoints); i < chunks; i++ {
				if err := runChunk(s, d, next.Claim, i, &effects); err != nil {
					t.Fatal(err)
				}
			}
			if len(effects) != chunks || s.Complete(ctx, next.Claim, idempotency.Stored{Status: 200}) != nil {
				t.Fatalf("effects %v: a chunk ran twice or not at all", effects)
			}
		})
	}
}

func TestIdempotencyStaleOwnerIsFenced(t *testing.T) {
	clk := NewClock(time.Unix(1000, 0))
	s, d, k := &Idempotency{Clock: clk, Lease: 10 * time.Second}, &DB{}, key(credA, "batch")
	var effects []int
	old := begin(t, s, k, "h")
	clk.Advance(11 * time.Second)
	fresh := begin(t, s, k, "h")
	if err := runChunk(s, d, old.Claim, 0, &effects); !errors.Is(err, idempotency.ErrClaimLost) || len(effects) != 0 {
		t.Fatalf("the stale owner's chunk must roll back: %v %v", err, effects)
	}
	for _, err := range []error{s.Complete(ctx, old.Claim, idempotency.Stored{Status: 200}), s.Release(ctx, old.Claim), s.Extend(ctx, old.Claim), s.Withhold(ctx, old.Claim, 201)} {
		if !errors.Is(err, idempotency.ErrClaimLost) {
			t.Fatalf("stale owner write accepted: %v", err)
		}
	}
	if err := runChunk(s, d, fresh.Claim, 0, &effects); err != nil || len(effects) != 1 {
		t.Fatal(err)
	}
}

func TestIdempotencyReleaseKeepsCheckpointsAndRollbackDoesNot(t *testing.T) {
	s, d, k := &Idempotency{}, &DB{}, key(credA, "batch")
	var effects []int
	c := begin(t, s, k, "h").Claim
	_ = runChunk(s, d, c, 0, &effects)
	failing := d.WithTx(ctx, db.TxOptions{}, func(cx context.Context, tx db.Tx) error {
		_ = s.Checkpoint(cx, tx, c, 1, []byte{1})
		return errors.New("chunk failed")
	})
	if failing == nil {
		t.Fatal("expected rollback")
	}
	if err := s.Release(ctx, c); err != nil {
		t.Fatal(err)
	}
	h := begin(t, s, k, "h")
	if len(h.Checkpoints) != 1 || h.Checkpoints[0][0] != 0 || h.Claim.Gen != 2 {
		t.Fatalf("a retry resumes after the committed chunk only: %+v", h)
	}
}

func TestIdempotencyCheckpointValidation(t *testing.T) {
	s, d := &Idempotency{}, &DB{}
	c := begin(t, s, key(credA, "b"), "h").Claim
	cp := func(i int, b string) error {
		return d.WithTx(ctx, db.TxOptions{}, func(cx context.Context, tx db.Tx) error {
			return s.Checkpoint(cx, tx, c, i, []byte(b))
		})
	}
	first, second := cp(0, "a"), cp(0, "a")
	if first != nil || second != nil {
		t.Fatal("same index and bytes must be a no-op")
	}
	if err := cp(0, "other"); !errors.Is(err, idempotency.ErrCheckpointConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if err := cp(5, "x"); !errors.Is(err, idempotency.ErrCheckpointGap) {
		t.Fatalf("gap: %v", err)
	}
}

func TestIdempotencyCheckpointMustPrecedeSeal(t *testing.T) {
	s, d := &Idempotency{}, &DB{}
	c := begin(t, s, key(credA, "b"), "h").Claim
	err := d.WithTx(ctx, db.TxOptions{}, func(cx context.Context, tx db.Tx) error {
		e := &Emitter{Tx: tx.(*Tx)}
		_ = e.Emit(cx, events.Event{})
		if err := s.Checkpoint(cx, tx, c, 0, nil); err != nil {
			t.Fatal("checkpoint before Seal must work")
		}
		_, _ = e.Seal(cx)
		return s.Checkpoint(cx, tx, c, 1, nil)
	})
	if !errors.Is(err, idempotency.ErrCheckpointAfterSeal) {
		t.Fatalf("after Seal: %v", err)
	}
}

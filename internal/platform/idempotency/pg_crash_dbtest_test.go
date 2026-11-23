//go:build dbtest

package idempotency_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

var bg = context.Background()

func (e *pgEnv) key(v string) idempotency.Key {
	return idempotency.Key{Workspace: e.ws, Credential: idempotency.CredentialRef{Kind: "apikey", ID: "a"}, Scope: idempotency.Scope("POST", "/v1/batch"), Value: v}
}

func (e *pgEnv) begin(t *testing.T, k idempotency.Key, hash string) idempotency.Handle {
	t.Helper()
	h, err := e.store.Begin(bg, k, []byte(hash))
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	return h
}

func codeOf(err error) apperr.Code {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

// chunk is one batch chunk transaction: a business effect and the checkpoint commit together or not at all.
func (e *pgEnv) chunk(c idempotency.Claim, i int, who string, mid func(tx db.Tx)) error {
	return e.db.WithTx(bg, db.TxOptions{Workspace: e.ws, Retry: 0}, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO effects VALUES ($1, $2, $3)", e.ws, i, who); err != nil {
			return err
		}
		if err := e.store.Checkpoint(ctx, tx, c, i, []byte(fmt.Sprintf("r%d", i))); err != nil {
			return err
		}
		if mid != nil {
			mid(tx)
		}
		return nil
	})
}

func (e *pgEnv) effects(t *testing.T) (n int) {
	t.Helper()
	if err := e.admin.QueryRow(bg, "SELECT count(*) FROM effects").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPGOwnerDiesAfterEveryChunkThenTakeover(t *testing.T) {
	env := startPG(t, 10*time.Second)
	const chunks = 3
	for dead := 0; dead <= chunks; dead++ {
		k := env.key(fmt.Sprint("dead", dead))
		owner := env.begin(t, k, "h")
		for i := 0; i < dead; i++ {
			if err := env.chunk(owner.Claim, i, "old", nil); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := env.store.Begin(bg, k, []byte("h")); codeOf(err) != apperr.CodeRequestInProgress {
			t.Fatalf("dead=%d: a running lease answers request_in_progress, got %v", dead, err)
		}
		env.fake.Advance(11 * time.Second)
		next := env.begin(t, k, "h")
		if next.Claim.Gen == owner.Claim.Gen || len(next.Checkpoints) != dead || (dead > 0 && string(next.Checkpoints[dead-1]) != fmt.Sprintf("r%d", dead-1)) {
			t.Fatalf("dead=%d: takeover gen %d checkpoints %q", dead, next.Claim.Gen, next.Checkpoints)
		}
		for i := dead; i < chunks; i++ {
			if err := env.chunk(next.Claim, i, "new", nil); err != nil {
				t.Fatal(err)
			}
		}
		// the stale owner is fenced on every write and its chunk rolls back
		before := env.effects(t)
		if err := env.chunk(owner.Claim, chunks, "stale", nil); !errors.Is(err, idempotency.ErrClaimLost) {
			t.Fatalf("stale Checkpoint: %v", err)
		}
		for name, err := range map[string]error{"Extend": env.store.Extend(bg, owner.Claim), "Complete": env.store.Complete(bg, owner.Claim, idempotency.Stored{Status: 200}),
			"Release": env.store.Release(bg, owner.Claim), "Withhold": env.store.Withhold(bg, owner.Claim, 200)} {
			if !errors.Is(err, idempotency.ErrClaimLost) {
				t.Fatalf("stale %s: %v", name, err)
			}
		}
		if env.effects(t) != before {
			t.Fatal("the stale owner's chunk must roll back")
		}
		if err := env.store.Complete(bg, next.Claim, idempotency.Stored{Status: 200, Body: []byte(`{"n":3}`)}); err != nil {
			t.Fatal(err)
		}
	}
	if want := 4 * chunks; env.effects(t) != want {
		t.Fatalf("every chunk effect must run exactly once per request: %d effects, want %d", env.effects(t), want)
	}
}

// TestPGRealCrashKillsConnectionMidChunk terminates the owner's backend after the effect and the checkpoint were written and before
// COMMIT: both vanish, and the takeover (after the lease) re-runs the chunk.
func TestPGRealCrashKillsConnectionMidChunk(t *testing.T) {
	env := startPG(t, 5*time.Second)
	k := env.key("crash")
	owner := env.begin(t, k, "h")
	if err := env.chunk(owner.Claim, 0, "ok", nil); err != nil {
		t.Fatal(err)
	}
	err := env.chunk(owner.Claim, 1, "doomed", func(tx db.Tx) {
		var pid int
		_ = tx.QueryRow(bg, "SELECT pg_backend_pid()").Scan(&pid)
		if _, err := env.admin.Exec(bg, "SELECT pg_terminate_backend($1)", pid); err != nil {
			t.Error(err)
		}
	})
	if err == nil {
		t.Fatal("the killed chunk must fail")
	}
	if env.effects(t) != 1 {
		t.Fatalf("the killed chunk's effect must not be visible: %d effects", env.effects(t))
	}
	env.fake.Advance(6 * time.Second)
	next := env.begin(t, k, "h")
	if len(next.Checkpoints) != 1 || next.Claim.Gen == owner.Claim.Gen {
		t.Fatalf("takeover must see only the committed chunk: %q gen %d", next.Checkpoints, next.Claim.Gen)
	}
	if err := env.chunk(next.Claim, 1, "again", nil); err != nil || env.effects(t) != 2 {
		t.Fatalf("re-run: %v effects %d", err, env.effects(t))
	}
}

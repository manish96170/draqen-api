//go:build dbtest

package idempotency_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestPGBatchChunkCheckpointStaysResumableUnderTheFence(t *testing.T) {
	env := startPG(t, 5*time.Second)
	k := env.key("batch-fenced")
	owner := env.begin(t, k, "h")
	err := env.db.WithTx(env.fenced(owner.Claim), db.TxOptions{Workspace: env.ws}, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO effects VALUES ($1, 0, 'c0')", env.ws); err != nil {
			return err
		}
		return env.store.Checkpoint(ctx, tx, owner.Claim, 0, []byte("r0"))
	})
	if err != nil {
		t.Fatal(err)
	}
	env.fake.Advance(6 * time.Second)
	next := env.begin(t, k, "h")
	if len(next.Checkpoints) != 1 || next.Claim.Gen == owner.Claim.Gen {
		t.Fatalf("a checkpointed chunk is resumable: %q", next.Checkpoints)
	}
}

func TestPGClaimTokenIsNeverReusedAfterDeletion(t *testing.T) {
	env := startPG(t, 5*time.Second)
	k := env.key("aba")
	old := env.begin(t, k, "h")
	env.fake.Advance(6 * time.Second)
	nw := env.begin(t, k, "h")
	if err := env.store.Release(bg, nw.Claim); err != nil {
		t.Fatal(err)
	}
	fresh := env.begin(t, k, "other-hash")
	if fresh.Claim.Gen == old.Claim.Gen {
		t.Fatal("token reused")
	}
	for name, err := range map[string]error{"Complete": env.store.Complete(bg, old.Claim, idempotency.Stored{Status: 200}),
		"Release": env.store.Release(bg, old.Claim), "Withhold": env.store.Withhold(bg, old.Claim, 200), "Extend": env.store.Extend(bg, old.Claim)} {
		if !errors.Is(err, idempotency.ErrClaimLost) {
			t.Fatalf("stale %s on the re-created row: %v", name, err)
		}
	}
	if err := env.store.Complete(bg, fresh.Claim, idempotency.Stored{Status: 200}); err != nil {
		t.Fatal(err)
	}
}

func TestPGCallerWorkspaceIsEnforced(t *testing.T) {
	env := startPG(t, 5*time.Second)
	k := env.key("tenant")
	h := env.begin(t, k, "h")
	if err := env.store.Complete(bg, h.Claim, idempotency.Stored{Status: 200, Body: []byte(`{"private":true}`)}); err != nil {
		t.Fatal(err)
	}
	actor := func(ws uuid.UUID) context.Context {
		return reqctx.WithActor(bg, reqctx.Actor{WorkspaceID: ws, UserID: uuid.New(), MemberType: "internal", ActorType: "user"})
	}
	if got, err := env.store.Begin(actor(uuid.New()), k, []byte("h")); err == nil || got.Replay != nil || codeOf(err) != apperr.CodeForbidden {
		t.Fatalf("a foreign-workspace actor must not read the row: %v %+v", err, got.Replay)
	}
	if got, err := env.store.Begin(actor(env.ws), k, []byte("h")); err != nil || got.Replay == nil {
		t.Fatalf("the owning workspace's actor replays: %v", err)
	}
	if codeOf(env.store.Extend(actor(uuid.New()), h.Claim)) != apperr.CodeForbidden {
		t.Fatal("writes are refused for a foreign actor too")
	}
}

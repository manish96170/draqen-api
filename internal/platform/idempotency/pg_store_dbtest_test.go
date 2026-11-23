//go:build dbtest

package idempotency_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

func TestPGReplayReuseWithheldOversizeAndIsolation(t *testing.T) {
	env := startPG(t, 30*time.Second)
	k := env.key("k")
	h := env.begin(t, k, "h1")
	ref, grp := uuid.New(), uuid.New()
	st := idempotency.Stored{Status: 201, Headers: map[string]string{"ETag": `"v1"`}, ResourceRef: ref, ChangeGroupID: grp, LastSyncID: 42, ETag: `"v1"`, Body: []byte{0, 1, 2, '"', '{'}}
	if err := env.store.Complete(bg, h.Claim, st); err != nil {
		t.Fatal(err)
	}
	got := env.begin(t, k, "h1")
	if got.Replay == nil || got.Replay.Status != 201 || got.Replay.ResourceRef != ref || got.Replay.ChangeGroupID != grp || got.Replay.LastSyncID != 42 ||
		!bytes.Equal(got.Replay.Body, st.Body) || got.Replay.Headers["ETag"] != `"v1"` {
		t.Fatalf("replay: %+v", got.Replay)
	}
	if _, err := env.store.Begin(bg, k, []byte("h2")); codeOf(err) != apperr.CodeIdempotencyKeyReuse {
		t.Fatalf("other hash: %v", err)
	}
	other := k
	other.Credential.ID = "b"
	if h := env.begin(t, other, "h1"); h.Replay != nil || h.Claim.Gen < 1 {
		t.Fatal("another credential must not see the answer")
	}
	other = k
	other.Workspace = uuid.New()
	if h := env.begin(t, other, "h1"); h.Replay != nil {
		t.Fatal("another workspace must not see the answer")
	}
	// reveal-once: status only, the marker never reaches the table
	w := env.key("wh")
	wh := env.begin(t, w, "h")
	if err := env.store.Withhold(bg, wh.Claim, 201); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.Begin(bg, w, []byte("h")); codeOf(err) != apperr.CodeReplayUnavailable {
		t.Fatalf("withheld replay: %v", err)
	}
	big := env.key("big")
	bh := env.begin(t, big, "h")
	if err := env.store.Complete(bg, bh.Claim, idempotency.Stored{Status: 200, Body: bytes.Repeat([]byte("x"), 64<<10+1)}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.Begin(bg, big, []byte("h")); codeOf(err) != apperr.CodeReplayUnavailable {
		t.Fatalf("oversize replay: %v", err)
	}
	var stored int
	if err := env.admin.QueryRow(bg, "SELECT count(*) FROM idempotency_keys WHERE key IN ('wh','big') AND (response_body IS NOT NULL OR response_headers IS NOT NULL)").Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("withheld and oversize rows keep no body: %d %v", stored, err)
	}
	if _, err := env.store.Begin(bg, k, nil); codeOf(err) != apperr.CodeValidationFailed {
		t.Fatal("an empty hash is refused")
	}
}

func TestPGKeyRulesRLSAndExpiry(t *testing.T) {
	env := startPG(t, 30*time.Second)
	bad := env.key("k")
	bad.Credential = idempotency.CredentialRef{Kind: "system"}
	if _, err := env.store.Begin(bg, bad, []byte("h")); codeOf(err) != apperr.CodeValidationFailed {
		t.Fatal("a system credential on an http scope is refused")
	}
	sys := idempotency.Key{Workspace: env.ws, Credential: idempotency.CredentialRef{Kind: "system"}, Scope: idempotency.ExternalScope("ext", "mail"), Value: "m1"}
	if h := env.begin(t, sys, "h"); h.Claim.Gen < 1 {
		t.Fatal("internal scope claims as system")
	}
	var seen int
	err := env.db.WithTx(bg, db.TxOptions{Workspace: uuid.New()}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM idempotency_keys").Scan(&seen)
	})
	if err != nil || seen != 0 {
		t.Fatalf("RLS: a foreign workspace sees %d rows (%v)", seen, err)
	}
	k := env.key("exp")
	h := env.begin(t, k, "h")
	_ = env.store.Complete(bg, h.Claim, idempotency.Stored{Status: 200})
	env.fake.Advance(24*time.Hour + time.Second)
	if h := env.begin(t, k, "other-hash"); h.Replay != nil || h.Claim.Gen < 1 {
		t.Fatal("after 24 h the key is new, even with another hash")
	}
}

func TestPGCheckpointRulesReleaseAndExtend(t *testing.T) {
	env := startPG(t, 10*time.Second)
	k := env.key("cp")
	o := env.begin(t, k, "h")
	cp := func(i int, b string) error {
		return env.db.WithTx(bg, db.TxOptions{Workspace: env.ws}, func(ctx context.Context, tx db.Tx) error {
			return env.store.Checkpoint(ctx, tx, o.Claim, i, []byte(b))
		})
	}
	if err := cp(1, "x"); !errors.Is(err, idempotency.ErrCheckpointGap) {
		t.Fatalf("gap: %v", err)
	}
	if err := cp(0, "a"); err != nil {
		t.Fatal(err)
	}
	if err := cp(0, "a"); err != nil {
		t.Fatalf("same bytes is a no-op: %v", err)
	}
	if err := cp(0, "b"); !errors.Is(err, idempotency.ErrCheckpointConflict) {
		t.Fatalf("conflict: %v", err)
	}
	err := env.db.WithTx(bg, db.TxOptions{Workspace: env.ws}, func(ctx context.Context, tx db.Tx) error {
		return env.store.Checkpoint(ctx, sealedTx{tx}, o.Claim, 1, []byte("z"))
	})
	if !errors.Is(err, idempotency.ErrCheckpointAfterSeal) {
		t.Fatalf("after Seal: %v", err)
	}
	env.fake.Advance(8 * time.Second)
	if err := env.store.Extend(bg, o.Claim); err != nil {
		t.Fatal(err)
	}
	env.fake.Advance(8 * time.Second)
	if _, err := env.store.Begin(bg, k, []byte("h")); codeOf(err) != apperr.CodeRequestInProgress {
		t.Fatal("Extend keeps a live owner: 16 s after Begin the lease still runs")
	}
	if err := env.store.Release(bg, o.Claim); err != nil {
		t.Fatal(err)
	}
	if n := env.begin(t, k, "h"); n.Claim.Gen == o.Claim.Gen || len(n.Checkpoints) != 1 {
		t.Fatalf("Release with checkpoints ends the lease and keeps them: gen %d %q", n.Claim.Gen, n.Checkpoints)
	}
	k2 := env.key("plain")
	p := env.begin(t, k2, "h")
	if err := env.store.Release(bg, p.Claim); err != nil {
		t.Fatal(err)
	}
	if n := env.begin(t, k2, "other"); n.Claim.Gen < 1 {
		t.Fatal("Release without checkpoints deletes the claim: an immediate retry owns a fresh one")
	}
}

type sealedTx struct{ db.Tx }

func (sealedTx) Sealed() bool { return true }

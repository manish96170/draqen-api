package testkit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

var (
	ctx   = context.Background()
	ws    = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	credA = idempotency.CredentialRef{Kind: "apikey", ID: "a"}
	credB = idempotency.CredentialRef{Kind: "apikey", ID: "b"}
)

func key(c idempotency.CredentialRef, k string) idempotency.Key {
	return idempotency.Key{Workspace: ws, Credential: c, Scope: "sc", Value: k}
}

func code(t *testing.T, err error) apperr.Code {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		t.Fatalf("not an apperr: %T %v", err, err)
	}
	return ae.Code
}

func begin(t *testing.T, s *Idempotency, k idempotency.Key, hash string) idempotency.Handle {
	t.Helper()
	h, err := s.Begin(ctx, k, []byte(hash))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestIdempotencyIsolationHashAndInProgress(t *testing.T) {
	var s Idempotency
	if h := begin(t, &s, key(credA, "k"), "h1"); h.Replay != nil || h.Claim.Gen != 1 {
		t.Fatal("first call must own the key")
	}
	begin(t, &s, key(credB, "k"), "h1")
	if _, err := s.Begin(ctx, key(credA, "k"), []byte("h1")); code(t, err) != apperr.CodeRequestInProgress {
		t.Fatal("want request_in_progress")
	}
	if _, err := s.Begin(ctx, key(credA, "k"), []byte("h2")); code(t, err) != apperr.CodeIdempotencyKeyReuse {
		t.Fatal("want idempotency_key_reuse")
	}
}

func TestIdempotencyReplayWithheldOversizeAndEmptyBody(t *testing.T) {
	var s Idempotency
	ok, wh, big := key(credA, "ok"), key(credA, "wh"), key(credA, "big")
	empty := begin(t, &s, ok, "h")
	if err := s.Complete(ctx, empty.Claim, idempotency.Stored{Status: 204}); err != nil {
		t.Fatal(err)
	}
	if h := begin(t, &s, ok, "h"); h.Replay == nil || h.Replay.Status != 204 {
		t.Fatal("a completed empty-body response must replay as success")
	}
	_ = s.Withhold(ctx, begin(t, &s, wh, "h").Claim, 201)
	if _, err := s.Begin(ctx, wh, []byte("h")); code(t, err) != apperr.CodeReplayUnavailable {
		t.Fatal("reveal-once replay must be replay_unavailable")
	}
	_ = s.Complete(ctx, begin(t, &s, big, "h").Claim, idempotency.Stored{Status: 200, Body: make([]byte, 64<<10+1)})
	if _, err := s.Begin(ctx, big, []byte("h")); code(t, err) != apperr.CodeReplayUnavailable {
		t.Fatal("oversized replay must be replay_unavailable")
	}
}

func TestIdempotencyStoredValuesAreCopied(t *testing.T) {
	var s Idempotency
	k := key(credA, "k")
	body, hdr := []byte("abc"), map[string]string{"A": "1"}
	_ = s.Complete(ctx, begin(t, &s, k, "h").Claim, idempotency.Stored{Status: 200, Body: body, Headers: hdr})
	body[0], hdr["A"] = 'X', "2"
	r1 := begin(t, &s, k, "h").Replay
	r1.Body[1], r1.Headers["A"] = 'Y', "3"
	r2 := begin(t, &s, k, "h").Replay
	if string(r2.Body) != "abc" || r2.Headers["A"] != "1" {
		t.Fatalf("stored replay aliased: %q %v", r2.Body, r2.Headers)
	}
}

func TestIdempotencyReleaseWithoutCheckpointsAndInjectedFailure(t *testing.T) {
	var s Idempotency
	k := key(credA, "k")
	_ = s.Release(ctx, begin(t, &s, k, "h").Claim)
	h := begin(t, &s, k, "other")
	if h.Replay != nil || h.Claim.Gen != 1 {
		t.Fatal("a plain release frees the key for a new request")
	}
	s.Fail("complete", errors.New("boom"))
	if err := s.Complete(ctx, h.Claim, idempotency.Stored{}); err == nil {
		t.Fatal("injected failure not returned")
	}
}

func TestIdempotencyLeaseExtendAndExpiry(t *testing.T) {
	clk := NewClock(time.Unix(1000, 0))
	s := &Idempotency{Clock: clk, Lease: 10 * time.Second}
	k := key(credA, "k")
	h := begin(t, s, k, "h")
	clk.Advance(8 * time.Second)
	if err := s.Extend(ctx, h.Claim); err != nil {
		t.Fatal(err)
	}
	clk.Advance(8 * time.Second)
	if _, err := s.Begin(ctx, k, []byte("h")); code(t, err) != apperr.CodeRequestInProgress {
		t.Fatal("an extended lease still protects the owner")
	}
	clk.Advance(25 * time.Hour)
	if h2 := begin(t, s, k, "new"); h2.Claim.Gen != 1 || h2.Replay != nil {
		t.Fatal("a key past 24 h is a new key")
	}
}

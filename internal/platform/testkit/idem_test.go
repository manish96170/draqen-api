package testkit

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

var (
	ctx   = context.Background()
	ws    = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	credA = idempotency.CredentialRef{Kind: "apikey", ID: "a"}
	credB = idempotency.CredentialRef{Kind: "apikey", ID: "b"}
)

func code(t *testing.T, err error) apperr.Code {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		t.Fatalf("not an apperr: %T", err)
	}
	return ae.Code
}

func TestIdempotencyIsolationHashAndInProgress(t *testing.T) {
	var s Idempotency
	if h, err := s.Begin(ctx, ws, credA, "sc", "k", []byte("h1")); err != nil || h.Replay != nil {
		t.Fatal("first call must own the key")
	}
	if _, err := s.Begin(ctx, ws, credB, "sc", "k", []byte("h1")); err != nil {
		t.Fatal("another credential must not share the key")
	}
	if _, err := s.Begin(ctx, ws, credA, "sc", "k", []byte("h1")); code(t, err) != apperr.CodeRequestInProgress {
		t.Fatal("want request_in_progress")
	}
	if _, err := s.Begin(ctx, ws, credA, "sc", "k", []byte("h2")); code(t, err) != apperr.CodeIdempotencyKeyReuse {
		t.Fatal("want idempotency_key_reuse")
	}
}

func TestIdempotencyReplayAndReveal(t *testing.T) {
	var s Idempotency
	_, _ = s.Begin(ctx, ws, credA, "sc", "k", []byte("h"))
	if err := s.Complete(ctx, ws, credA, "sc", "k", idempotency.Stored{Status: 201, Body: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	h, _ := s.Begin(ctx, ws, credA, "sc", "k", []byte("h"))
	if h.Replay == nil || h.Replay.Status != 201 {
		t.Fatal("complete must replay")
	}
	_, _ = s.Begin(ctx, ws, credA, "sc", "r", []byte("h"))
	_ = s.Withhold(ctx, ws, credA, "sc", "r", 201)
	h, _ = s.Begin(ctx, ws, credA, "sc", "r", []byte("h"))
	if h.Replay == nil || h.Replay.Body != nil {
		t.Fatal("withheld replays the status only")
	}
}

func TestIdempotencyChunkCheckpointsSurviveRelease(t *testing.T) {
	var s Idempotency
	var d DB
	_, _ = s.Begin(ctx, ws, credA, "sc", "b", []byte("h"))
	cp := func(i int, fail bool) error {
		return d.WithTx(ctx, db.TxOptions{}, func(c context.Context, tx db.Tx) error {
			if err := s.Checkpoint(c, tx, ws, credA, "sc", "b", i, []byte{byte(i)}); err != nil {
				return err
			}
			if fail {
				return errors.New("chunk rolled back")
			}
			return nil
		})
	}
	if err := cp(0, false); err != nil {
		t.Fatal(err)
	}
	if err := cp(1, true); err == nil {
		t.Fatal("expected rollback")
	}
	if err := s.Release(ctx, ws, credA, "sc", "b"); err != nil {
		t.Fatal(err)
	}
	h, err := s.Begin(ctx, ws, credA, "sc", "b", []byte("h"))
	if err != nil || len(h.Checkpoints) != 1 || h.Checkpoints[0][0] != 0 {
		t.Fatalf("retry must resume after the committed chunk only: %v %v", h, err)
	}
	if err := s.Checkpoint(ctx, &Tx{}, ws, credA, "sc", "b", 5, nil); err == nil {
		t.Fatal("a gap must fail")
	}
}

func TestIdempotencyReleaseWithoutCheckpointsAndInjectedFailure(t *testing.T) {
	var s Idempotency
	_, _ = s.Begin(ctx, ws, credA, "sc", "k", []byte("h"))
	_ = s.Release(ctx, ws, credA, "sc", "k")
	if h, err := s.Begin(ctx, ws, credA, "sc", "k", []byte("other")); err != nil || h.Replay != nil {
		t.Fatal("a plain release frees the key for a new request")
	}
	s.Fail("complete", errors.New("boom"))
	if err := s.Complete(ctx, ws, credA, "sc", "k", idempotency.Stored{}); err == nil {
		t.Fatal("injected failure not returned")
	}
}

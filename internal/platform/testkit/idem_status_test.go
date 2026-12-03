package testkit

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

func TestIdempotencyFakeRefusesStatusOutsideHTTPRangeLikePostgres(t *testing.T) {
	var s Idempotency
	k := key(credA, "bad")
	c := begin(t, &s, k, "h").Claim
	big := make([]byte, 64<<10+1)
	for _, st := range []int{-1, 0, 99, 600, 65736} {
		if err := s.Withhold(ctx, c, st); !errors.Is(err, idempotency.ErrInvalidStatus) {
			t.Fatalf("Withhold(%d): %v", st, err)
		}
		for _, body := range [][]byte{nil, big} {
			if err := s.Complete(ctx, c, idempotency.Stored{Status: st, Body: body}); !errors.Is(err, idempotency.ErrInvalidStatus) {
				t.Fatalf("Complete(%d, %d bytes): %v", st, len(body), err)
			}
		}
		if _, err := s.Begin(ctx, k, []byte("h")); code(t, err) != apperr.CodeRequestInProgress {
			t.Fatalf("a refused status %d must leave the claim in progress", st)
		}
	}
	for _, st := range []int{100, 599} {
		if err := s.Withhold(ctx, begin(t, &s, key(credA, "w"+string(rune('a'+st%7))), "h").Claim, st); err != nil {
			t.Fatalf("boundary Withhold(%d): %v", st, err)
		}
	}
	if err := s.Complete(ctx, c, idempotency.Stored{Status: 599}); err != nil {
		t.Fatalf("boundary Complete: %v", err)
	}
}

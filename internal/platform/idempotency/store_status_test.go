package idempotency

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestStatusOutsideHTTPRangeIsRefusedBeforeConversion(t *testing.T) {
	k := Key{Workspace: uuid.New(), Credential: CredentialRef{Kind: "apikey", ID: "a"}, Scope: Scope("POST", "/v1/x"), Value: "v"}
	c := Claim{Key: k, Gen: 1}
	d := &recDB{}
	s := NewPostgres(d, clock.Fake(time.Unix(1, 0)), Options{})
	for _, st := range []int{-1, 0, 99, 600, 65736} {
		if err := s.Withhold(context.Background(), c, st); !errors.Is(err, ErrInvalidStatus) {
			t.Fatalf("Withhold(%d): %v", st, err)
		}
		if err := s.Complete(context.Background(), c, Stored{Status: st}); !errors.Is(err, ErrInvalidStatus) {
			t.Fatalf("Complete(%d): %v", st, err)
		}
	}
	if len(d.got) != 0 {
		t.Fatalf("invalid status reached the database: %d calls", len(d.got))
	}
}

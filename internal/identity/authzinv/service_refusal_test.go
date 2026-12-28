package authzinv

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestInputRefusals(t *testing.T) {
	install(t)
	_ = run(wsA, func(ctx context.Context, tx db.Tx) error {
		if err := MarkDirty(ctx, tx, Mark{Reason: "t"}); !errors.Is(err, ErrNothingDirty) {
			t.Errorf("empty: %v", err)
		}
		if err := MarkDirty(ctx, tx, Mark{Reason: "t", Scopes: []Scope{"galaxy"}}); !errors.Is(err, ErrBadScope) {
			t.Errorf("scope: %v", err)
		}
		if err := MarkDirty(ctx, tx, Mark{Reason: "t", Users: []uuid.UUID{uuid.Nil}}); !errors.Is(err, ErrBadScope) {
			t.Errorf("nil user: %v", err)
		}
		return nil
	})
	if err := MarkDirty(context.Background(), nil, Mark{Reason: "t", Scopes: []Scope{ScopeUser}}); !errors.Is(err, ErrNoTxContext) {
		t.Errorf("no tx: %v", err)
	}
}

func TestMoreThanHundredUsersOmitsUserIDs(t *testing.T) {
	s := install(t)
	users := make([]uuid.UUID, MaxUserIDs+1)
	for i := range users {
		users[i] = uuid.UUID{0: 1, 14: byte(i / 200), 15: byte(i)}
	}
	_ = run(wsA, func(ctx context.Context, tx db.Tx) error {
		return MarkDirty(ctx, tx, Mark{Reason: "t", Scopes: []Scope{ScopeUser}, Users: users})
	})
	if p := s.evs[0].Payload.(Payload); len(p.UserIDs) != 0 || len(s.bumps[0].Subjects) != MaxUserIDs+1 {
		t.Errorf("user ids %d, bumped %d", len(p.UserIDs), len(s.bumps[0].Subjects))
	}
}

func TestConcurrentTransactionsEachCoalesce(t *testing.T) {
	s := install(t)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = run(wsA, func(ctx context.Context, tx db.Tx) error {
				for j := 0; j < 5; j++ {
					if err := MarkDirty(ctx, tx, Mark{Reason: "t", Scopes: []Scope{ScopeUser}, Users: []uuid.UUID{u1}}); err != nil {
						return err
					}
				}
				return nil
			})
		}()
	}
	wg.Wait()
	if len(s.bumps) != 16 || len(s.evs) != 16 {
		t.Errorf("bumps %d events %d, want 16 each", len(s.bumps), len(s.evs))
	}
}

func TestReasonIsValidated(t *testing.T) {
	install(t)
	long := make([]byte, MaxReasonLen+1)
	for i := range long {
		long[i] = 'a'
	}
	_ = run(wsA, func(ctx context.Context, tx db.Tx) error {
		for _, r := range []string{"", "Role Updated", "role/updated", string(long)} {
			if err := MarkDirty(ctx, tx, Mark{Reason: r, Scopes: []Scope{ScopeTeam}}); !errors.Is(err, ErrBadReason) {
				t.Errorf("reason %q: %v", r, err)
			}
		}
		if err := MarkDirty(ctx, tx, Mark{Reason: "member.role_changed:x-1", Scopes: []Scope{ScopeTeam}}); err != nil {
			t.Errorf("valid reason: %v", err)
		}
		return nil
	})
}

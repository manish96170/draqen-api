package authzinv

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authzepoch"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestManyMutationsOneBumpOneEvent(t *testing.T) {
	s := install(t)
	err := run(wsA, func(ctx context.Context, tx db.Tx) error {
		for i := 0; i < 50; i++ {
			if err := MarkDirty(ctx, tx, Mark{Reason: []string{"role.updated", "member.role_changed"}[i%2], Scopes: []Scope{ScopeUser}, Users: []uuid.UUID{u2, u1}}); err != nil {
				return err
			}
		}
		return MarkDirty(ctx, tx, Mark{Reason: "late", Scopes: []Scope{ScopeWorkspace}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.bumps) != 1 || len(s.evs) != 1 {
		t.Fatalf("bumps %d events %d, want 1 and 1", len(s.bumps), len(s.evs))
	}
	if c := s.bumps[0]; !c.Roles || len(c.Subjects) != 2 {
		t.Errorf("change %+v: workspace scope raises roles, two users", c)
	}
	p := s.evs[0].Payload.(Payload)
	if p.Reason != "role.updated" || len(p.Scopes) != 2 || len(p.UserIDs) != 2 {
		t.Errorf("payload %+v: first reason, union of scopes and users", p)
	}
	if s.evs[0].Type != "authz.invalidated" || s.evs[0].Change == nil || s.evs[0].Change.Channels[0] != "sys" {
		t.Errorf("event %+v", s.evs[0])
	}
}

func TestUserScopeOnlyDoesNotRaiseRoles(t *testing.T) {
	s := install(t)
	_ = run(wsA, func(ctx context.Context, tx db.Tx) error {
		return MarkDirty(ctx, tx, Mark{Reason: "t", Scopes: []Scope{ScopeUser}, Users: []uuid.UUID{u1}})
	})
	if len(s.bumps) != 1 || s.bumps[0].Roles || s.evs[0].Payload.(Payload).Reason != "t" {
		t.Errorf("bumps %+v events %+v", s.bumps, s.evs)
	}
}

func TestRollbackBumpsAndEmitsNothing(t *testing.T) {
	s := install(t)
	boom := errors.New("boom")
	err := run(wsA, func(ctx context.Context, tx db.Tx) error {
		if err := MarkDirty(ctx, tx, Mark{Reason: "t", Scopes: []Scope{ScopeWorkspace}}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) || len(s.bumps)+len(s.evs) != 0 {
		t.Fatalf("err %v bumps %d events %d", err, len(s.bumps), len(s.evs))
	}
}

func TestSeparateTransactionsAndTenantsAreSeparate(t *testing.T) {
	s := install(t)
	for _, ws := range []uuid.UUID{wsA, wsB, wsA} {
		_ = run(ws, func(ctx context.Context, tx db.Tx) error {
			return MarkDirty(ctx, tx, Mark{Reason: "r", Scopes: []Scope{ScopeTeam}})
		})
	}
	if len(s.bumps) != 3 || len(s.evs) != 3 {
		t.Fatalf("bumps %d events %d, want one each per transaction", len(s.bumps), len(s.evs))
	}
	if got := s.evs[1].Entity.ID; got != wsB {
		t.Errorf("event of the second transaction names %v, want workspace B", got)
	}
}

func TestUnmarkedTransactionDoesNothing(t *testing.T) {
	s := install(t)
	_ = run(wsA, func(ctx context.Context, tx db.Tx) error { return Begin(ctx, tx) })
	if len(s.bumps)+len(s.evs) != 0 {
		t.Error("an unmarked transaction must not bump or emit")
	}
}

func TestBumpFailureAbortsTheCommit(t *testing.T) {
	s := install(t)
	s.bumpErr = authzepoch.ErrOutOfOrder
	err := run(wsA, func(ctx context.Context, tx db.Tx) error {
		return MarkDirty(ctx, tx, Mark{Reason: "t", Scopes: []Scope{ScopeWorkspace}})
	})
	if !errors.Is(err, authzepoch.ErrOutOfOrder) || len(s.evs) != 0 {
		t.Errorf("err %v events %d: a failed bump aborts the commit and emits nothing", err, len(s.evs))
	}
}

func TestSealedBeforeTheHookFailsClosed(t *testing.T) {
	s := install(t)
	s.seal = true
	err := run(wsA, func(ctx context.Context, tx db.Tx) error {
		return MarkDirty(ctx, tx, Mark{Reason: "t", Scopes: []Scope{ScopeWorkspace}})
	})
	if !errors.Is(err, ErrSealedFirst) || len(s.bumps) != 0 {
		t.Errorf("err %v bumps %d", err, len(s.bumps))
	}
}

func TestUsersOnlyMarkNeverEmitsNullScopes(t *testing.T) {
	s := install(t)
	_ = run(wsA, func(ctx context.Context, tx db.Tx) error {
		return MarkDirty(ctx, tx, Mark{Reason: "t", Users: []uuid.UUID{u1}})
	})
	p := s.evs[0].Payload.(Payload)
	raw, _ := json.Marshal(p)
	if len(p.Scopes) != 1 || p.Scopes[0] != ScopeUser || s.bumps[0].Roles || !strings.Contains(string(raw), `"scopes":["user"]`) {
		t.Errorf("payload %s bump %+v", raw, s.bumps[0])
	}
	if _, err := json.Marshal(event(wsA, "t", nil, nil).Payload); err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(event(wsA, "t", nil, nil).Payload); strings.Contains(string(raw), "null") {
		t.Errorf("scopes must never be null: %s", raw)
	}
}

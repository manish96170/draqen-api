package cycles_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func isStatus(err error, code apperr.Code) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code == code
}

// The service decides the atoms itself: no method answers without them, whatever the handler did.
func TestServiceEnforcesAtomsWithoutAHandler(t *testing.T) {
	e := newEnv(t)
	c := e.create(t, teamA, 40, 7)
	e.gate.DenyAtoms("cycle.manage")
	in := cycles.CreateInput{TeamID: teamA, StartsAt: dd(60), EndsAt: dd(67)}
	if _, err := e.svc.Create(e.ctx, e.tx, in); !isStatus(err, apperr.CodeForbidden) {
		t.Fatalf("create without cycle.manage: %v", err)
	}
	if _, err := e.svc.Update(e.ctx, e.tx, c.ID, cycles.UpdateInput{Name: cycles.Opt[string]{Set: true, Val: ptr("x")}}); !isStatus(err, apperr.CodeNotFound) {
		t.Fatalf("update without cycle.manage: %v", err)
	}
	if err := e.svc.Delete(e.ctx, e.tx, c.ID); !isStatus(err, apperr.CodeNotFound) {
		t.Fatalf("delete without cycle.manage: %v", err)
	}
	if _, err := e.svc.Get(e.ctx, e.tx, c.ID); err != nil {
		t.Fatalf("manage does not imply read denial: %v", err)
	}
	e.gate.DenyAtoms("cycle.read")
	if _, err := e.svc.Get(e.ctx, e.tx, c.ID); !isStatus(err, apperr.CodeNotFound) {
		t.Fatalf("get without cycle.read: %v", err)
	}
	if _, err := e.svc.List(e.ctx, e.tx, cycles.ListQuery{TeamID: teamA}); !isStatus(err, apperr.CodeNotFound) {
		t.Fatalf("list without cycle.read: %v", err)
	}
	if len(e.mem.rows) != 1 || len(e.ev.Evs) != 1 {
		t.Fatal("a denied call wrote something")
	}
}

func TestServiceRefusesAContextWithoutAnActor(t *testing.T) {
	e := newEnv(t)
	bare := context.Background()
	if _, err := e.svc.Get(bare, e.tx, uuid.New()); !errors.Is(err, cycles.ErrNoActor) {
		t.Fatalf("get: %v", err)
	}
	if _, err := e.svc.Create(bare, e.tx, cycles.CreateInput{TeamID: teamA}); !errors.Is(err, cycles.ErrNoActor) {
		t.Fatalf("create: %v", err)
	}
	if err := e.svc.Delete(bare, e.tx, uuid.New()); !errors.Is(err, cycles.ErrNoActor) {
		t.Fatalf("delete: %v", err)
	}
}

func TestPrivateTeamIsHiddenFromNonMembers(t *testing.T) {
	e := newEnv(t)
	c := e.create(t, teamA, 40, 7)
	e.mem.hidden[teamA] = true
	if _, err := e.svc.Get(e.ctx, e.tx, c.ID); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("get: %v", err)
	}
	if _, err := e.svc.List(e.ctx, e.tx, cycles.ListQuery{TeamID: teamA}); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("list: %v", err)
	}
	if _, err := e.svc.Create(e.ctx, e.tx, cycles.CreateInput{TeamID: teamA, StartsAt: dd(60), EndsAt: dd(67)}); !errors.Is(err, cycles.ErrTeamTarget) {
		t.Fatalf("create: %v", err)
	}
	if err := e.svc.Delete(e.ctx, e.tx, c.ID); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("delete: %v", err)
	}
	sys := reqctx.WithActor(e.ctx, reqctx.Actor{WorkspaceID: wsID, MemberType: "internal", ActorType: "system"})
	if _, err := e.svc.Get(sys, e.tx, c.ID); err != nil {
		t.Fatalf("system actor: %v", err)
	}
}

func TestServiceOtherWorkspaceIsNotFound(t *testing.T) {
	e := newEnv(t)
	c := e.create(t, teamA, 40, 7)
	other := reqctx.WithActor(e.ctx, reqctx.Actor{WorkspaceID: uuid.New(), UserID: uuid.New(), MemberType: "internal", ActorType: "user"})
	if _, err := e.svc.Get(other, e.tx, c.ID); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("get: %v", err)
	}
	if err := e.svc.Delete(other, e.tx, c.ID); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("delete: %v", err)
	}
}

// RULE-30: stored counters serve only an internal viewer of a cycle without restricted issues.
func TestRULE_30_LiveCountsForExternalViewersAndRestrictedCycles(t *testing.T) {
	e := newEnv(t)
	c := e.create(t, teamA, 40, 7)
	got, err := e.svc.Get(e.ctx, e.tx, c.ID)
	if err != nil || got.Counters.Scope != 0 || e.mem.live != 0 {
		t.Fatalf("internal, unrestricted: %v %+v live=%d", err, got.Counters, e.mem.live)
	}
	row := e.mem.rows[c.ID]
	row.Counters.Restricted = 2
	e.mem.rows[c.ID] = row
	if got, err = e.svc.Get(e.ctx, e.tx, c.ID); err != nil || got.Counters.Scope != 7 || got.Counters.Restricted != 2 {
		t.Fatalf("restricted: %v %+v", err, got.Counters)
	}
	row.Counters.Restricted = 0
	e.mem.rows[c.ID] = row
	guest := reqctx.WithActor(e.ctx, reqctx.Actor{WorkspaceID: wsID, UserID: uuid.New(), MemberType: "customer", ActorType: "user"})
	if got, err = e.svc.Get(guest, e.tx, c.ID); err != nil || got.Counters.Scope != 7 {
		t.Fatalf("customer viewer: %v %+v", err, got.Counters)
	}
}

// A caller without cycle.manage learns only the denial: an invisible team or an unavailable policy does not show through (reads run first, the gate
// answers before any read problem is returned).
func TestDeniedCreateLearnsNothingFromTheReads(t *testing.T) {
	e := newEnv(t)
	e.gate.DenyAtoms("cycle.manage")
	in := cycles.CreateInput{TeamID: teamA, StartsAt: dd(60), EndsAt: dd(67)}
	e.mem.hidden[teamA] = true
	if _, err := e.svc.Create(e.ctx, e.tx, in); !isStatus(err, apperr.CodeForbidden) {
		t.Fatalf("hidden team: %v", err)
	}
	e.mem.hidden[teamA] = false
	e.pol.err = cycles.ErrPolicyUnavailable
	if _, err := e.svc.Create(e.ctx, e.tx, in); !isStatus(err, apperr.CodeForbidden) {
		t.Fatalf("policy down: %v", err)
	}
}

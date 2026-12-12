package releases_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/releases"
)

var wsID = uuid.MustParse("00000000-0000-4000-8000-000000000001")

type env struct {
	ctx context.Context
	tx  *testkit.Tx
	mem *memStore
	ev  *rec
	svc *releases.Versions
}

func newEnv() *env {
	mem, ev := newMem(), &rec{}
	ctx := reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: wsID, UserID: uuid.New(), MemberType: "internal", ActorType: "user"})
	return &env{ctx: clock.WithContext(ctx, clock.Fake(t0)), tx: &testkit.Tx{}, mem: mem, ev: ev, svc: &releases.Versions{Store: mem, Events: ev, Vis: &testkit.Composer{}}}
}

func (e *env) create(t *testing.T, scope releases.ScopeType, team *uuid.UUID, name string) releases.Version {
	t.Helper()
	r, err := e.svc.Create(e.ctx, e.tx, releases.CreateInput{ScopeType: scope, TeamID: team, Name: name})
	if err != nil {
		t.Fatalf("create %q: %v", name, err)
	}
	return r.Version
}

func TestCreateEmitsAndRejectsDuplicateNames(t *testing.T) {
	e := newEnv()
	v := e.create(t, releases.ScopeTeam, &teamA, "v1.0")
	if v.State != releases.StatePlanned || v.Version != 1 || v.Origin != "native" {
		t.Fatalf("created: %+v", v)
	}
	if !reflect.DeepEqual(e.ev.types(), []string{"release.created"}) {
		t.Fatalf("events %v", e.ev.types())
	}
	// RULE-22: case-insensitive among the live versions of the same scope; another scope may reuse the name.
	if _, err := e.svc.Create(e.ctx, e.tx, releases.CreateInput{ScopeType: releases.ScopeTeam, TeamID: &teamA, Name: "V1.0"}); !errors.Is(err, releases.ErrNameTaken) {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := e.svc.Create(e.ctx, e.tx, releases.CreateInput{ScopeType: releases.ScopeTeam, TeamID: &teamB, Name: "v1.0"}); err != nil {
		t.Fatalf("same name in another team: %v", err)
	}
	if _, err := e.svc.Create(e.ctx, e.tx, releases.CreateInput{ScopeType: releases.ScopeWorkspace, Name: "v1.0"}); err != nil {
		t.Fatalf("same name in the workspace scope: %v", err)
	}
	if err := e.svc.Delete(e.ctx, e.tx, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Create(e.ctx, e.tx, releases.CreateInput{ScopeType: releases.ScopeTeam, TeamID: &teamA, Name: "v1.0"}); err != nil {
		t.Fatalf("name of a deleted version is free again: %v", err)
	}
}

func TestCreateValidation(t *testing.T) {
	e := newEnv()
	cases := map[string]releases.CreateInput{
		"team scope without team":   {ScopeType: releases.ScopeTeam, Name: "a"},
		"workspace with a team":     {ScopeType: releases.ScopeWorkspace, TeamID: &teamA, Name: "a"},
		"empty name":                {ScopeType: releases.ScopeWorkspace, Name: "  "},
		"bad date":                  {ScopeType: releases.ScopeWorkspace, Name: "a", ReleaseDate: ptr("31/12/2026")},
		"unknown scope":             {ScopeType: "galaxy", Name: "a"},
		"project scope with a team": {ScopeType: releases.ScopeProject, TeamID: &teamA, ProjectID: &projX, Name: "a"},
	}
	for name, in := range cases {
		var fe *releases.FieldError
		if _, err := e.svc.Create(e.ctx, e.tx, in); !errors.As(err, &fe) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(e.mem.rows) != 0 || len(e.ev.Evs) != 0 {
		t.Fatalf("a rejected create wrote: %d rows, %d events", len(e.mem.rows), len(e.ev.Evs))
	}
}

func ptr[T any](v T) *T { return &v }

func TestUpdateStateMachineEventsAndStamps(t *testing.T) {
	e := newEnv()
	v := e.create(t, releases.ScopeTeam, &teamA, "v1")
	e.ev.Evs = nil
	step := func(to releases.State) (releases.Result, error) {
		return e.svc.Update(e.ctx, e.tx, v.ID, releases.UpdateInput{State: &to})
	}
	r, err := step(releases.StateInProgress)
	if err != nil || r.Version.State != releases.StateInProgress || !reflect.DeepEqual(e.ev.types(), []string{"release.state_changed"}) {
		t.Fatalf("start: %v %+v %v", err, r.Version, e.ev.types())
	}
	e.ev.Evs = nil
	r, err = step(releases.StateReleased)
	if err != nil || r.Version.ReleasedAt == nil || !r.Version.ReleasedAt.Equal(t0) {
		t.Fatalf("release: %v %+v", err, r.Version)
	}
	if !reflect.DeepEqual(e.ev.types(), []string{"release.state_changed", "release.released"}) {
		t.Fatalf("events %v", e.ev.types())
	}
	if _, err := step(releases.StatePlanned); !errors.Is(err, releases.ErrInvalidTransition) {
		t.Fatalf("released -> planned: %v", err)
	}
	if r, err = step(releases.StateInProgress); err != nil || r.Version.ReleasedAt != nil {
		t.Fatalf("reopen must clear released_at: %v %+v", err, r.Version)
	}
	e.ev.Evs = nil
	same := releases.StateInProgress
	if r2, err := e.svc.Update(e.ctx, e.tx, v.ID, releases.UpdateInput{State: &same}); err != nil || r2.Version.Version != r.Version.Version || len(e.ev.Evs) != 0 {
		t.Fatalf("a no-op patch must not bump the version or emit: %v %+v %v", err, r2.Version, e.ev.types())
	}
}

func TestUpdateMetadataConflictAndOrder(t *testing.T) {
	e := newEnv()
	a, b := e.create(t, releases.ScopeTeam, &teamA, "a"), e.create(t, releases.ScopeTeam, &teamA, "b")
	name := "renamed"
	r, err := e.svc.Update(e.ctx, e.tx, a.ID, releases.UpdateInput{Name: &name, Description: releases.Opt[string]{Set: true, Val: ptr("notes")},
		ReleaseDate: releases.Opt[string]{Set: true, Val: ptr("2026-06-30")}, SortBefore: releases.Opt[uuid.UUID]{Set: true, Val: &b.ID}})
	if err != nil || r.Version.Name != name || r.Version.Description == nil || r.Version.ReleaseDate == nil || r.Version.SortKey == a.SortKey {
		t.Fatalf("update: %v %+v", err, r.Version)
	}
	if got := e.ev.Evs[len(e.ev.Evs)-1]; got.Type != "release.updated" {
		t.Fatalf("last event %s", got.Type)
	}
	stale := 1
	_, err = e.svc.Update(e.ctx, e.tx, a.ID, releases.UpdateInput{Expected: &stale, Name: ptr("x")})
	var ce *releases.ConflictError
	if !errors.As(err, &ce) || ce.Current.Version != 2 {
		t.Fatalf("stale expected_version: %v", err)
	}
	if _, err := e.svc.Update(e.ctx, e.tx, a.ID, releases.UpdateInput{Name: ptr("B")}); !errors.Is(err, releases.ErrNameTaken) {
		t.Fatalf("rename onto an existing name: %v", err)
	}
	if _, err := e.svc.Update(e.ctx, e.tx, a.ID, releases.UpdateInput{MoveUnresolvedTo: releases.Opt[uuid.UUID]{Set: true, Val: &b.ID}}); err == nil {
		t.Fatal("move_unresolved_to is F11-13 and must be refused here")
	}
	if _, err := e.svc.Update(e.ctx, e.tx, uuid.New(), releases.UpdateInput{Name: ptr("x")}); !errors.Is(err, releases.ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
}

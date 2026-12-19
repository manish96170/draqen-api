package releases_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/releases"
)

func TestDeleteBlockedByPublishedRelease(t *testing.T) {
	e := newEnv()
	v := e.create(t, releases.ScopeTeam, &teamA, "v1")
	e.mem.published[v.ID] = true
	if err := e.svc.Delete(e.ctx, e.tx, v.ID); !errors.Is(err, releases.ErrReleasePublished) {
		t.Fatalf("published: %v", err)
	}
	e.mem.published[v.ID] = false
	e.ev.Evs = nil
	if err := e.svc.Delete(e.ctx, e.tx, v.ID); err != nil || !reflect.DeepEqual(e.ev.types(), []string{"release.deleted"}) {
		t.Fatalf("delete: %v %v", err, e.ev.types())
	}
	if _, err := e.svc.Get(e.ctx, e.tx, v.ID); !errors.Is(err, releases.ErrNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
}

func TestCheckIssueScope(t *testing.T) {
	e := newEnv()
	ws := e.create(t, releases.ScopeWorkspace, nil, "ws")
	ta, tb := e.create(t, releases.ScopeTeam, &teamA, "ta"), e.create(t, releases.ScopeTeam, &teamB, "tb")
	issue := uuid.New()
	e.mem.issues[issue] = issueScope{team: teamA}
	ok := func(ids ...uuid.UUID) error { return e.svc.CheckIssueScope(e.ctx, e.tx, issue, ids) }
	if err := ok(ws.ID, ta.ID, ta.ID); err != nil {
		t.Fatalf("workspace and own team versions, with a duplicate id: %v", err)
	}
	if err := ok(); err != nil {
		t.Fatalf("no versions: %v", err)
	}
	if err := ok(ws.ID, tb.ID); !errors.Is(err, releases.ErrScopeMismatch) {
		t.Fatalf("one version of another team: %v", err)
	}
	if err := ok(ta.ID, uuid.New()); !errors.Is(err, releases.ErrNotFound) {
		t.Fatalf("unknown version: %v", err)
	}
}

func TestPrivateTeamVersionIsHidden(t *testing.T) {
	e := newEnv()
	v := e.create(t, releases.ScopeTeam, &teamA, "secret")
	e.mem.private[teamA] = true
	if _, err := e.svc.Get(e.ctx, e.tx, v.ID); !errors.Is(err, releases.ErrNotFound) {
		t.Fatalf("get: %v", err)
	}
	if _, err := e.svc.Update(e.ctx, e.tx, v.ID, releases.UpdateInput{Name: ptr("x")}); !errors.Is(err, releases.ErrNotFound) {
		t.Fatalf("update: %v", err)
	}
	if pg, err := e.svc.List(e.ctx, e.tx, releases.ListQuery{}); err != nil || len(pg.Nodes) != 0 {
		t.Fatalf("list: %v %d", err, len(pg.Nodes))
	}
	if _, err := e.svc.Create(e.ctx, e.tx, releases.CreateInput{ScopeType: releases.ScopeTeam, TeamID: &teamA, Name: "n"}); !errors.Is(err, releases.ErrScopeTarget) {
		t.Fatalf("create in an invisible team: %v", err)
	}
}

// Workspace and project versions stage the same events as team versions (ordering E), with their routing hints in Scope.
func TestEveryScopeStagesItsEvents(t *testing.T) {
	e := newEnv()
	cases := []struct {
		in         releases.CreateInput
		team, proj bool
	}{
		{releases.CreateInput{ScopeType: releases.ScopeWorkspace, Name: "ws"}, false, false},
		{releases.CreateInput{ScopeType: releases.ScopeTeam, TeamID: &teamA, Name: "tm"}, true, false},
		{releases.CreateInput{ScopeType: releases.ScopeProject, ProjectID: &projX, Name: "pj"}, false, true},
	}
	for _, c := range cases {
		e.ev.Evs = nil
		r, err := e.svc.Create(e.ctx, e.tx, c.in)
		if err != nil || len(e.ev.Evs) != 1 || e.ev.Evs[0].Type != "release.created" {
			t.Fatalf("%s create: %v %v", c.in.ScopeType, err, e.ev.types())
		}
		sc := e.ev.Evs[0].Scope
		if (sc.TeamID != uuid.Nil) != c.team || (sc.ProjectID != uuid.Nil) != c.proj || e.ev.Evs[0].Entity.ID != r.Version.ID {
			t.Fatalf("%s: scope %+v", c.in.ScopeType, sc)
		}
		e.ev.Evs = nil
		to := releases.StateReleased
		if _, err := e.svc.Update(e.ctx, e.tx, r.Version.ID, releases.UpdateInput{State: &to, Name: ptr(c.in.Name + "2")}); err != nil ||
			!reflect.DeepEqual(e.ev.types(), []string{"release.updated", "release.state_changed", "release.released"}) {
			t.Fatalf("%s update: %v %v", c.in.ScopeType, err, e.ev.types())
		}
		e.ev.Evs = nil
		if err := e.svc.Delete(e.ctx, e.tx, r.Version.ID); err != nil || !reflect.DeepEqual(e.ev.types(), []string{"release.deleted"}) {
			t.Fatalf("%s delete: %v %v", c.in.ScopeType, err, e.ev.types())
		}
	}
}

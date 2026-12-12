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

// Workspace and project versions are written and audited like team versions; their events wait for a catalogue ordering scope
// (TestCatalogueOrdersReleaseEventsByTeam).
func TestNonTeamVersionsAreWritten(t *testing.T) {
	e := newEnv()
	for _, in := range []releases.CreateInput{{ScopeType: releases.ScopeWorkspace, Name: "ws"}, {ScopeType: releases.ScopeProject, ProjectID: &projX, Name: "pj"}} {
		if r, err := e.svc.Create(e.ctx, e.tx, in); err != nil || r.Version.ID == uuid.Nil {
			t.Fatalf("%s: %v", in.ScopeType, err)
		}
		if len(e.ev.Evs) != 0 || e.ev.Audits[len(e.ev.Audits)-1] != "release.created" {
			t.Fatalf("%s: events %v audits %v", in.ScopeType, e.ev.types(), e.ev.Audits)
		}
	}
}

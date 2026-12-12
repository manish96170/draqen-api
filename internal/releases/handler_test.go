package releases_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/releases"
)

var versionOps = map[string]bool{"listVersions": true, "createVersion": true, "getPlanningVersion": true, "updateVersion": true, "deleteVersion": true, "listVersionIssues": true}

type srv struct {
	*testkit.Server
	e    *env
	me   testkit.TestActor
	gate *testkit.Authorizer
}

func newServer(t *testing.T) *srv {
	t.Helper()
	e, gate := newEnv(), &testkit.Authorizer{}
	var routes []router.Route
	for _, r := range gen.Routes {
		if versionOps[r.OperationID] {
			r.Idempotent = false // the Idempotency-Key middleware is the router's and has its own tests; TestRoutesDeclared pins the flag
			r.Entitlement = ""   // the entitlement middleware has its own tests; TestRoutesDeclared pins the key
			routes = append(routes, r)
		}
	}
	d := releases.Deps{DB: &testkit.DB{}, Gate: gate, Svc: e.svc}
	s := testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: map[string]router.Handler{
		"listVersions": releases.ListVersions(d), "createVersion": releases.CreateVersion(d), "getPlanningVersion": releases.GetPlanningVersion(d),
		"updateVersion": releases.UpdateVersion(d), "deleteVersion": releases.DeleteVersion(d), "listVersionIssues": releases.ListVersionIssues(d)}})
	return &srv{Server: s, e: e, me: s.Member(t, s.Workspace("alpha", "active"), "internal"), gate: gate}
}

// The e.ctx of the service has the workspace of the memStore rows; the HTTP actor has its own, so the helper seeds through the service.
func (s *srv) seed(t *testing.T, scope releases.ScopeType, team *uuid.UUID, name string) releases.Version {
	t.Helper()
	s.e.ctx = clock.WithContext(s.me.Context(context.Background()), clock.Fake(t0))
	return s.e.create(t, scope, team, name)
}

func TestRoutesDeclared(t *testing.T) {
	want := map[string]struct {
		method, pattern, ent string
		perms                []string
		idem                 bool
	}{
		"listVersions":       {"GET", "/v1/versions", "versions", []string{"version.read"}, false},
		"createVersion":      {"POST", "/v1/versions", "versions", []string{"version.manage"}, true},
		"getPlanningVersion": {"GET", "/v1/versions/{id}", "versions", []string{"version.read"}, false},
		"updateVersion":      {"PATCH", "/v1/versions/{id}", "versions", []string{"release.manage", "version.manage"}, true},
		"deleteVersion":      {"DELETE", "/v1/versions/{id}", "versions", []string{"version.manage"}, false},
		"listVersionIssues":  {"GET", "/v1/versions/{id}/issues", "versions", []string{"release.read"}, false},
	}
	for _, r := range gen.Routes {
		w, ok := want[r.OperationID]
		if !ok {
			continue
		}
		if r.Method != w.method || r.Pattern != w.pattern || r.Entitlement != w.ent || r.Idempotent != w.idem || r.Module != "releases" ||
			len(r.Permissions) != len(w.perms) || (len(w.perms) > 0 && r.Permissions[0] != w.perms[0]) {
			t.Errorf("%s: %+v", r.OperationID, r)
		}
		delete(want, r.OperationID)
	}
	if len(want) != 0 {
		t.Fatalf("routes missing: %v", want)
	}
}

func TestCreateGetListUpdateDeleteRoundTrip(t *testing.T) {
	s := newServer(t)
	team := uuid.New().String()
	r := s.Do(t, s.me, "POST", "/v1/versions", `{"scope_type":"team","team_id":"`+team+`","name":" v1.0 ","release_date":"2026-06-30"}`)
	if r.Status != http.StatusCreated {
		t.Fatalf("create %d %s", r.Status, r.Body)
	}
	var res struct {
		Success bool
		Version releases.DTO
	}
	r.JSON(t, &res)
	v := res.Version
	if !res.Success || v.Name != "v1.0" || v.State != "planned" || v.ReleaseDate == nil || *v.ReleaseDate != "2026-06-30" || v.Version != 1 {
		t.Fatalf("created %+v", v)
	}
	path := "/v1/versions/" + v.ID.String()
	var got releases.DTO
	if g := s.Do(t, s.me, "GET", path, nil); g.Status != 200 {
		t.Fatalf("get %d", g.Status)
	} else if g.JSON(t, &got); got.ID != v.ID {
		t.Fatalf("got %+v", got)
	}
	var page struct {
		Nodes    []releases.DTO
		PageInfo struct{ HasNextPage bool }
	}
	s.Do(t, s.me, "GET", "/v1/versions", nil).JSON(t, &page)
	if len(page.Nodes) != 1 || page.PageInfo.HasNextPage {
		t.Fatalf("list %+v", page)
	}
	if u := s.Do(t, s.me, "PATCH", path, `{"state":"in_progress","expected_version":1}`); u.Status != 200 {
		t.Fatalf("patch %d %s", u.Status, u.Body)
	}
	if u := s.Do(t, s.me, "PATCH", path, `{"state":"planned"}`); u.Status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid transition %d %s", u.Status, u.Body)
	}
	if d := s.Do(t, s.me, "DELETE", path, nil); d.Status != http.StatusNoContent {
		t.Fatalf("delete %d", d.Status)
	}
	if g := s.Do(t, s.me, "GET", path, nil); g.Status != http.StatusNotFound {
		t.Fatalf("get after delete %d", g.Status)
	}
}

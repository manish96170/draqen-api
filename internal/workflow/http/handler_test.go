package workflowhttp_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	workflowhttp "github.com/manish96170/draqen-api/internal/workflow/http"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

var ops = []string{"getTeamIssueTypes", "putTeamIssueTypes", "getStatusVisibility", "putStatusVisibility"}

// gate denies the listed atoms with the problems of the real Authorizer (404 when hidden, else 403, both with a message).
type gate struct {
	testkit.Authorizer
	deny map[string]bool
}

func (g *gate) Require(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope, hide bool) error {
	switch {
	case !g.deny[atom]:
		return nil
	case hide:
		return apperr.NotFound("resource")
	}
	return apperr.New(apperr.CodeForbidden, "")
}

func denying(atoms ...string) *gate {
	g := &gate{deny: map[string]bool{}}
	for _, a := range atoms {
		g.deny[a] = true
	}
	return g
}

func newServer(t *testing.T, gate authz.Authorizer, m *mem) *testkit.Server {
	t.Helper()
	svc, err := teamtypes.New(teamtypes.Deps{Authz: gate, Store: m, Rebinds: m, Targets: m, Mode: m, Emit: m, Bump: m})
	if err != nil {
		t.Fatal(err)
	}
	vis, err := teamtypes.NewVisibility(gate, m, m, m)
	if err != nil {
		t.Fatal(err)
	}
	d := workflowhttp.Deps{DB: &testkit.DB{}, Gate: gate, TeamTypes: svc, Visibility: vis}
	var routes []router.Route
	for _, r := range designedRoutes() {
		r.Idempotent = false // the Idempotency-Key middleware is the router's
		r.Entitlement = ""   // EntitlementMW is the router's and has its own tests; the generated route is pinned in TestMountedRoutesAreTheVisibilityOnes
		routes = append(routes, r)
	}
	return testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: map[string]router.Handler{
		"getTeamIssueTypes": workflowhttp.GetTeamIssueTypes(d), "putTeamIssueTypes": workflowhttp.PutTeamIssueTypes(d),
		"getStatusVisibility": workflowhttp.GetStatusVisibility(d), "putStatusVisibility": workflowhttp.PutStatusVisibility(d)}})
}

// designedRoutes builds the two team issue types routes by hand: they are not generated (their fragment stays designed) but the handlers
// are tested with the contract's atoms, so the route table here is what the contract says.
func designedRoutes() []router.Route {
	var out []router.Route
	for _, r := range gen.Routes {
		if r.OperationID == "getStatusVisibility" || r.OperationID == "putStatusVisibility" {
			out = append(out, r)
		}
	}
	out = append(out,
		router.Route{Method: "GET", Pattern: "/v1/teams/{id}/issue-types", OperationID: "getTeamIssueTypes", Auth: "bearer", Permissions: []string{"workflow.read"}, Module: "workflow"},
		router.Route{Method: "PUT", Pattern: "/v1/teams/{id}/issue-types", OperationID: "putTeamIssueTypes", Auth: "bearer", Module: "workflow",
			Permissions: []string{"issue_type.enable", "team.settings.workflow.edit"}})
	return out
}

func TestMountedRoutesAreTheVisibilityOnes(t *testing.T) {
	got := map[string]router.Route{}
	for _, r := range gen.Routes {
		for _, o := range ops {
			if r.OperationID == o {
				got[o] = r
			}
		}
	}
	if len(got) != 2 || got["getStatusVisibility"].Pattern != "/v1/statuses/{id}/visibility" || got["putStatusVisibility"].Entitlement != "workflow_custom" {
		t.Fatalf("generated routes %+v: only the two status visibility operations are mounted; the team issue types operations stay designed", got)
	}
	if got["putStatusVisibility"].Permissions[0] != "workflow.status.visibility.manage" {
		t.Fatalf("atoms %v", got["putStatusVisibility"].Permissions)
	}
}

func TestTeamIssueTypesRoundTrip(t *testing.T) {
	m := newMem()
	s := newServer(t, &gate{}, m)
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	path := "/v1/teams/" + team.String() + "/issue-types"
	var v teamtypes.View
	if r := s.Do(t, me, "GET", path, nil); r.Status != http.StatusOK {
		t.Fatalf("get %d %s", r.Status, r.Body)
	} else {
		r.JSON(t, &v)
	}
	if v.TeamID != team || len(v.Items) != 1 || v.TransitionMode != "free" || v.Version != 1 {
		t.Fatalf("view %+v", v)
	}
	body := map[string]any{"expected_version": 1, "items": []map[string]any{{"issue_type_id": typA, "workflow_id": wf1, "enabled": true, "position": 4}}}
	if r := s.Do(t, me, "PUT", path, body); r.Status != http.StatusOK {
		t.Fatalf("put %d %s", r.Status, r.Body)
	}
	if m.rows[typA].Position != 4 || m.version != 2 {
		t.Fatalf("not written: %+v v%d", m.rows[typA], m.version)
	}
	if r := s.Do(t, me, "PUT", path, body); r.Status != http.StatusConflict {
		t.Fatalf("stale version %d", r.Status)
	}
}

func TestPutBodyProblems(t *testing.T) {
	s := newServer(t, &gate{}, newMem())
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	path := "/v1/teams/" + team.String() + "/issue-types"
	for name, c := range map[string]struct {
		body   string
		status int
	}{
		"no expected_version": {`{"items":[]}`, 400}, "unknown field": {`{"expected_version":1,"items":[],"x":1}`, 400},
		"bad uuid": {`{"expected_version":1,"items":[{"issue_type_id":"nope"}]}`, 400}, "empty body": {``, 400},
	} {
		if r := s.Do(t, me, "PUT", path, c.body); r.Status != c.status {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
	if r := s.Do(t, me, "PUT", "/v1/teams/not-a-uuid/issue-types", `{"expected_version":1,"items":[]}`); r.Status != 400 {
		t.Errorf("bad path id %d", r.Status)
	}
}

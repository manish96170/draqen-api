package issueviews_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/issueviews"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

var viewID = uuid.MustParse("00000000-0000-4000-8000-0000000000a1")

func newServer(t *testing.T, gate *testkit.Authorizer, st issueviews.DisplayStore) *testkit.Server {
	t.Helper()
	var routes []router.Route
	for _, r := range gen.Routes {
		if r.OperationID == "getViewMeDisplay" || r.OperationID == "putViewMeDisplay" || r.OperationID == "deleteViewMeDisplay" {
			r.Idempotent = false // the Idempotency-Key middleware is the router's and has its own tests; TestRoutesDeclared pins the flag
			routes = append(routes, r)
		}
	}
	d := issueviews.Deps{DB: &testkit.DB{}, Gate: gate, Store: st}
	return testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: map[string]router.Handler{
		"getViewMeDisplay": issueviews.GetViewMeDisplay(d), "putViewMeDisplay": issueviews.PutViewMeDisplay(d),
		"deleteViewMeDisplay": issueviews.DeleteViewMeDisplay(d)}})
}

func TestRoutesDeclared(t *testing.T) {
	want := map[string][]string{"getViewMeDisplay": {"me.prefs.edit", "view.read"}, "putViewMeDisplay": {"me.prefs.edit", "view.read"}, "deleteViewMeDisplay": {"me.prefs.edit", "view.read"}}
	for _, r := range gen.Routes {
		if p, ok := want[r.OperationID]; ok {
			if r.Pattern != "/v1/views/{id}/me-display" || len(r.Permissions) != len(p) {
				t.Errorf("%s: %+v", r.OperationID, r)
			}
			if idem := r.OperationID == "putViewMeDisplay"; r.Idempotent != idem {
				t.Errorf("%s: Idempotent = %v", r.OperationID, r.Idempotent)
			}
			delete(want, r.OperationID)
		}
	}
	if len(want) != 0 {
		t.Fatalf("routes missing: %v", want)
	}
}

func TestGetPutDeleteRoundTrip(t *testing.T) {
	s := newServer(t, &testkit.Authorizer{}, newMemStore(viewID))
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	path := "/v1/views/" + viewID.String() + "/me-display"
	var st issueviews.State
	if r := s.Do(t, me, "GET", path, nil); r.Status != http.StatusOK {
		t.Fatalf("get %d %s", r.Status, r.Body)
	} else if r.JSON(t, &st); st.Version != 0 || string(st.Display) != "{}" {
		t.Fatalf("empty override = %+v", st)
	}
	r := s.Do(t, me, "PUT", path, `{"display":{"layout":"board"},"collapsed_groups":["g1"],"expected_version":0}`)
	if r.Status != http.StatusOK {
		t.Fatalf("put %d %s", r.Status, r.Body)
	}
	r.JSON(t, &st)
	if st.Version != 1 || len(st.CollapsedGroups) != 1 {
		t.Fatalf("saved = %+v", st)
	}
	if r := s.Do(t, me, "PUT", path, `{"display":{"layout":"list"},"expected_version":1}`); r.Status != http.StatusOK {
		t.Fatalf("second put %d", r.Status)
	}
	if r := s.Do(t, me, "DELETE", path, nil); r.Status != http.StatusNoContent {
		t.Fatalf("delete %d", r.Status)
	}
	s.Do(t, me, "GET", path, nil).JSON(t, &st)
	if st.Version != 0 {
		t.Fatalf("after delete %+v", st)
	}
}

func TestPutProblems(t *testing.T) {
	s := newServer(t, &testkit.Authorizer{}, newMemStore(viewID))
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	path := "/v1/views/" + viewID.String() + "/me-display"
	s.Do(t, me, "PUT", path, `{"display":{}}`)
	cases := []struct {
		name, body string
		status     int
	}{
		{"unknown key", `{"display":{"nope":1}}`, 400},
		{"unknown nested key", `{"display":{"board":{"x":1}}}`, 400},
		{"unknown body field", `{"display":{},"extra":1}`, 400},
		{"missing display", `{"collapsed_groups":[]}`, 400},
		{"stale version", `{"display":{},"expected_version":7}`, 409},
		{"create over existing", `{"display":{},"expected_version":0}`, 409},
	}
	for _, c := range cases {
		if r := s.Do(t, me, "PUT", path, c.body); r.Status != c.status {
			t.Errorf("%s: status %d, want %d: %s", c.name, r.Status, c.status, r.Body)
		}
	}
	var p struct {
		Extensions struct{ Current issueviews.State }
	}
	s.Do(t, me, "PUT", path, `{"display":{},"expected_version":7}`).JSON(t, &p)
	if p.Extensions.Current.Version != 1 {
		t.Fatalf("conflict current = %+v", p.Extensions.Current)
	}
}

func TestNotFoundAndOwnRows(t *testing.T) {
	st := newMemStore(viewID)
	s := newServer(t, &testkit.Authorizer{}, st)
	ws := s.Workspace("alpha", "active")
	a, b := s.Member(t, ws, "internal"), s.Member(t, ws, "internal")
	path := "/v1/views/" + viewID.String() + "/me-display"
	if r := s.Do(t, a, "GET", "/v1/views/"+uuid.NewString()+"/me-display", nil); r.Status != http.StatusNotFound {
		t.Fatalf("unknown view %d", r.Status)
	}
	if r := s.Do(t, a, "GET", "/v1/views/not-a-uuid/me-display", nil); r.Status != http.StatusBadRequest {
		t.Fatalf("bad id %d", r.Status)
	}
	s.Do(t, a, "PUT", path, `{"display":{"density":"compact"}}`)
	var got issueviews.State
	s.Do(t, b, "GET", path, nil).JSON(t, &got)
	if got.Version != 0 {
		t.Fatalf("user b sees a's row: %+v", got)
	}
	s.Do(t, b, "DELETE", path, nil)
	s.Do(t, a, "GET", path, nil).JSON(t, &got)
	if got.Version != 1 || !json.Valid(got.Display) {
		t.Fatalf("b's delete touched a's row: %+v", got)
	}
}

package cycles_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

var cycleOps = map[string]bool{"listCycles": true, "createCycle": true, "getCycle": true, "updateCycle": true, "deleteCycle": true, "previewCycleCompletion": true,
	"getCycleCapacity": true, "putCycleCapacity": true}

type srv struct {
	*testkit.Server
	e      *env
	me     testkit.TestActor
	capSet *capSetting
}

// newServer mounts the eight handlers over a service on the in-memory store. withKey false is the store without a cursor key.
func newServer(t *testing.T) *srv {
	t.Helper()
	e := newEnv(t)
	e.svc.WithCompletions(&memComps{w: newWorld(), mem: e.mem})
	mc := newMemCap()
	mc.all = true
	cs := &capSetting{}
	e.svc.WithCapacity(mc, cs)
	var routes []router.Route
	for _, r := range gen.Routes {
		if cycleOps[r.OperationID] {
			r.Idempotent = false // the Idempotency-Key middleware is the router's and has its own tests; TestRoutesDeclared pins the flag
			r.Entitlement = ""   // the entitlement middleware has its own tests; TestRoutesDeclared pins the key
			routes = append(routes, r)
		}
	}
	d := cycles.Deps{DB: &testkit.DB{}, Gate: e.gate, Svc: e.svc}
	withClock := func(next router.Handler) router.Handler {
		return func(ctx context.Context, r *router.Request) (*router.Response, error) {
			return next(clock.WithContext(ctx, e.clk), r)
		}
	}
	s := testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Middleware: []router.Middleware{withClock}, Handlers: map[string]router.Handler{
		"listCycles": cycles.ListCycles(d), "createCycle": cycles.CreateCycle(d), "getCycle": cycles.GetCycle(d),
		"updateCycle": cycles.UpdateCycle(d), "deleteCycle": cycles.DeleteCycle(d), "previewCycleCompletion": cycles.PreviewCycleCompletion(d),
		"getCycleCapacity": cycles.GetCycleCapacity(d), "putCycleCapacity": cycles.PutCycleCapacity(d)}})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	e.ctx = clock.WithContext(me.Context(context.Background()), e.clk)
	return &srv{Server: s, e: e, me: me, capSet: cs}
}

func TestRoutesDeclared(t *testing.T) {
	want := map[string]struct {
		method, pattern, perm string
		idem                  bool
	}{
		"listCycles":             {"GET", "/v1/cycles", "cycle.read", false},
		"createCycle":            {"POST", "/v1/cycles", "cycle.manage", true},
		"updateCycle":            {"PATCH", "/v1/cycles/{id}", "cycle.manage", true},
		"getCycle":               {"GET", "/v1/cycles/{id}", "cycle.read", false},
		"deleteCycle":            {"DELETE", "/v1/cycles/{id}", "cycle.manage", false},
		"previewCycleCompletion": {"GET", "/v1/cycles/{id}/complete-preview", "cycle.complete", false},
		"getCycleCapacity":       {"GET", "/v1/cycles/{id}/capacity", "cycle.read", false},
		"putCycleCapacity":       {"PUT", "/v1/cycles/{id}/capacity", "cycle.capacity.edit", true},
	}
	for _, r := range gen.Routes {
		w, ok := want[r.OperationID]
		if !ok {
			continue
		}
		if r.Method != w.method || r.Pattern != w.pattern || r.Entitlement != "core" || r.Idempotent != w.idem || r.Module != "cycles" ||
			len(r.Permissions) != 1 || r.Permissions[0] != w.perm {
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
	team := teamA.String()
	r := s.Do(t, s.me, "POST", "/v1/cycles", `{"team_id":"`+team+`","name":" Sprint 1 ","starts_at":"2026-03-01T00:00:00Z","ends_at":"2026-03-15T00:00:00Z"}`)
	if r.Status != http.StatusCreated {
		t.Fatalf("create %d %s", r.Status, r.Body)
	}
	var res struct {
		Success bool
		Cycle   cycles.DTO
	}
	r.JSON(t, &res)
	c := res.Cycle
	if !res.Success || *c.Name != "Sprint 1" || c.State != cycles.StateUpcoming || c.Number != 1 || c.Version != 1 || c.CapacityUnit != cycles.UnitPoints {
		t.Fatalf("created %+v", c)
	}
	path := "/v1/cycles/" + c.ID.String()
	var got cycles.DTO
	if g := s.Do(t, s.me, "GET", path, nil); g.Status != 200 {
		t.Fatalf("get %d", g.Status)
	} else if g.JSON(t, &got); got.ID != c.ID {
		t.Fatalf("got %+v", got)
	}
	if u := s.Do(t, s.me, "PATCH", path, `{"name":null,"expected_version":1}`); u.Status != 200 {
		t.Fatalf("patch %d %s", u.Status, u.Body)
	}
	if u := s.Do(t, s.me, "PATCH", path, `{"name":"x","expected_version":1}`); u.Status != http.StatusConflict {
		t.Fatalf("stale version %d %s", u.Status, u.Body)
	}
	if d := s.Do(t, s.me, "DELETE", path, nil); d.Status != http.StatusNoContent {
		t.Fatalf("delete %d", d.Status)
	}
	if g := s.Do(t, s.me, "GET", path, nil); g.Status != http.StatusNotFound {
		t.Fatalf("get after delete %d", g.Status)
	}
}

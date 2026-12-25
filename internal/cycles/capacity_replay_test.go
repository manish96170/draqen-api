package cycles_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type replayRig struct {
	s          *testkit.Server
	e          *env
	gate       *ownGate
	set        *capSetting
	runs       int
	alice, bob testkit.TestActor
	cycle      uuid.UUID
}

func newReplayRig(t *testing.T) *replayRig {
	t.Helper()
	e := newEnv(t)
	g := &ownGate{Authorizer: e.gate}
	r := &replayRig{e: e, gate: g, set: &capSetting{}}
	cy := e.create(t, teamA, 40, 7)
	r.cycle = cy.ID
	app := &bootstrap.App{Authz: g, DB: &testkit.DB{}}
	decl := cycles.ReplayRoutes(app, e.mem, r.set)
	var routes []router.Route
	for _, rt := range gen.Routes {
		if rt.OperationID == "putCycleCapacity" {
			rt.Entitlement = ""
			routes = append(routes, rt)
		}
	}
	if len(routes) != 1 || len(decl) != 1 || decl["putCycleCapacity"].Mode != router.IdemStoreBody || decl["putCycleCapacity"].Authorize == nil {
		t.Fatalf("routes %d decl %+v", len(routes), decl)
	}
	h := map[string]router.Handler{"putCycleCapacity": func(context.Context, *router.Request) (*router.Response, error) {
		r.runs++
		return router.JSON(http.StatusOK, map[string]any{"n": r.runs}), nil
	}}
	idem := &router.IdempotencyConfig{Store: &testkit.Idempotency{}, Options: router.IdempotencyOptions{Routes: decl,
		RevealOnce: func(string) bool { return false }, ClaimOnly: func(string) bool { return false }}}
	withClock := func(next router.Handler) router.Handler {
		return func(ctx context.Context, q *router.Request) (*router.Response, error) {
			return next(clock.WithContext(ctx, e.clk), q)
		}
	}
	r.s = testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: h, Idempotency: idem, Middleware: []router.Middleware{withClock}})
	ws := r.s.Workspace("alpha", "active")
	r.alice, r.bob = r.s.Member(t, ws, "internal"), r.s.Member(t, ws, "internal")
	e.mem.mu.Lock()
	c := e.mem.rows[cy.ID]
	c.WorkspaceID = r.alice.Actor.WorkspaceID
	e.mem.rows[cy.ID] = c
	e.mem.mu.Unlock()
	return r
}

// raw sends the put without the problem check of the testkit client (the fake authorizer renders a denial without a message).
func (r *replayRig) raw(t *testing.T, a testkit.TestActor, key, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, r.s.URL+"/v1/cycles/"+r.cycle.String()+"/capacity", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	req.Header.Set("Authorization", a.Token)
	req.Header.Set("X-Draqen-Workspace", a.Workspace.Slug)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode, resp.Header.Get("Idempotent-Replay")
}

func (r *replayRig) put(t *testing.T, a testkit.TestActor, key, body string) testkit.Result {
	t.Helper()
	return r.s.DoHeader(t, a, http.MethodPut, "/v1/cycles/"+r.cycle.String()+"/capacity", body, http.Header{"Idempotency-Key": {key}})
}

func TestCapacityPutReplaysTheStoredBodyAndRunsOnce(t *testing.T) {
	r := newReplayRig(t)
	body := capBody(capRow(uA, "5"))
	first := r.put(t, r.alice, "k1", body)
	second := r.put(t, r.alice, "k1", body)
	if first.Status != 200 || second.Status != 200 || string(first.Body) != string(second.Body) || second.Header.Get("Idempotent-Replay") != "true" || r.runs != 1 {
		t.Fatalf("%d %s / %d %s runs %d", first.Status, first.Body, second.Status, second.Body, r.runs)
	}
}

func TestCapacityReplayAsksTheEditAtomAndIsRefusedAfterRevocation(t *testing.T) {
	r := newReplayRig(t)
	body := capBody(capRow(uA, "5"))
	r.put(t, r.alice, "k1", body)
	r.gate.asked, r.gate.scopes = nil, nil
	r.e.gate.DenyAtoms("cycle.capacity.edit")
	if st, _ := r.raw(t, r.alice, "k1", body); st != http.StatusForbidden || r.runs != 1 {
		t.Fatalf("revoked: %d runs %d", st, r.runs)
	}
	if len(r.gate.asked) != 1 || r.gate.asked[0] != "cycle.capacity.edit" || r.gate.scopes[0].TeamID != teamA {
		t.Fatalf("replay asked %v %+v", r.gate.asked, r.gate.scopes)
	}
}

func TestCapacityReplayHonoursOwnOnlyOnTheRowsOfTheBody(t *testing.T) {
	r := newReplayRig(t)
	own := capBody(capRow(r.alice.Actor.UserID, "5"))
	if first := r.put(t, r.alice, "k1", own); first.Status != 200 {
		t.Fatalf("%d %s", first.Status, first.Body)
	}
	r.gate.ownOnly = true
	if again := r.put(t, r.alice, "k1", own); again.Status != 200 || again.Header.Get("Idempotent-Replay") != "true" {
		t.Fatalf("own row replay %d", again.Status)
	}
	foreign := capBody(capRow(uB, "5"))
	r.gate.ownOnly = false
	r.put(t, r.alice, "k2", foreign)
	r.gate.ownOnly = true
	if st, rep := r.raw(t, r.alice, "k2", foreign); st != http.StatusForbidden || rep != "" {
		t.Fatalf("a foreign row must not replay for an own_only holder: %d", st)
	}
}

func TestCapacityReplayHidesAPrivateTeam(t *testing.T) {
	r := newReplayRig(t)
	body := capBody(capRow(uA, "5"))
	r.put(t, r.alice, "k1", body)
	r.e.mem.hidden[teamA] = true
	if st, _ := r.raw(t, r.alice, "k1", body); st != http.StatusNotFound || r.runs != 1 {
		t.Fatalf("%d", st)
	}
}

func TestOtherActorNeverReplaysACapacityPut(t *testing.T) {
	r := newReplayRig(t)
	body := capBody(capRow(uA, "5"))
	r.put(t, r.alice, "k1", body)
	if got := r.put(t, r.bob, "k1", body); got.Header.Get("Idempotent-Replay") != "" || r.runs != 2 {
		t.Fatalf("bob replayed alice: %d runs %d", got.Status, r.runs)
	}
}

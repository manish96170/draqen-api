//go:build dbtest

package customers_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// authzShape is one grant shape of the oracle matrix. viewAs shapes act as persona `tag` on behalf of the admin persona `admin` (the intersection of both scopes).
type authzShape struct {
	name        string
	cells       []authz.Cell
	adminCells  []authz.Cell // view-as: the admin persona's cells (nil: not a view-as shape)
	unrestraind bool         // exactly one unconditional workspace allow: the only shape that may read aggregates
}

func writeCells() []authz.Cell {
	return []authz.Cell{cRNew, cREdit, cRDel, cRLink, cIssUp, cIss}
}

func (q *reqRig) shapes(c3 uuid.UUID) []authzShape {
	r := customers.AtomRequestRead
	f := customers.AtomFinancialRead
	return []authzShape{
		{name: "workspace allow", cells: []authz.Cell{cRead, cReq, cFinR}, unrestraind: true},
		{name: "workspace allow + customer deny", cells: []authz.Cell{cRead, cReq, cFinR, denyScoped(r, q.c2), denyScoped(f, q.c2)}},
		{name: "customer allow only", cells: []authz.Cell{cRead, scoped(r, q.c1), scoped(f, q.c1)}},
		{name: "two customer allows", cells: []authz.Cell{cRead, scoped(r, q.c1), scoped(r, c3), scoped(f, q.c1), scoped(f, c3)}},
		{name: "allow-all + two customer denies", cells: []authz.Cell{cRead, cReq, cFinR, denyScoped(r, q.c1), denyScoped(r, c3), denyScoped(f, q.c1)}},
		{name: "view-as intersection of two customer scopes", cells: []authz.Cell{cRead, scoped(r, q.c1), scoped(r, c3), scoped(f, q.c1), scoped(f, c3)},
			adminCells: []authz.Cell{cRead, scoped(r, q.c1), scoped(r, q.c2), scoped(f, q.c1), scoped(f, q.c2)}},
	}
}

// actorFor builds the actor of a shape: a plain persona, or a view-as of persona tag by the admin persona.
func (q *reqRig) actorFor(sh authzShape, tag, admin string) reqctx.Actor {
	a := q.actor(tag)
	if sh.adminCells != nil {
		a.ViewAsID, a.OnBehalfOf = uid("viewas/"+q.tag), q.user(admin)
	}
	return a
}

func (q *reqRig) shapeSvc(t *testing.T, sh authzShape, tag, admin string) {
	t.Helper()
	pp := map[string][]authz.Cell{tag: append(append([]authz.Cell{}, sh.cells...), writeCells()...)}
	if sh.adminCells != nil {
		pp[admin] = append(append([]authz.Cell{}, sh.adminCells...), writeCells()...)
	}
	q.svcOnly = q.personasSvc(t, pp, true)
}

// oracleEnv is the seeded world of the oracle: requests of three customers, all linked to issue 1.
type oracleEnv struct {
	q      *reqRig
	c3     uuid.UUID
	reqs   map[uuid.UUID]uuid.UUID // request -> customer
	names  map[uuid.UUID]string
	svc    *customers.Service
	actor  reqctx.Actor
	denied map[uuid.UUID]bool
}

// For EVERY read path and EVERY shape the output holds no customer or request that the per-row authorizer denies.
func TestEveryReadPathHonoursThePerRowAuthorizer(t *testing.T) {
	q := newReqRig(t, "or1", nil)
	e := &oracleEnv{q: q, c3: q.insertRaw(t, "Gamma", "arr_cents=77;currency='USD';arr_base_cents=77"), reqs: map[uuid.UUID]uuid.UUID{}}
	for i, c := range []uuid.UUID{q.c1, q.c2, e.c3, q.c1, q.c2, e.c3} {
		id := q.req(t, "admin", c, "r"+itoaT(i))
		q.link(t, id, 1)
		e.reqs[id] = c
	}
	e.names = map[uuid.UUID]string{q.c1: "Acme", q.c2: "Beta", e.c3: "Gamma"}
	for i, sh := range q.shapes(e.c3) {
		tag, admin := "shape"+itoaT(i), "adm"+itoaT(i)
		q.shapeSvc(t, sh, tag, admin)
		e.svc, e.actor, e.denied = q.svcOnly, q.actorFor(sh, tag, admin), map[uuid.UUID]bool{}
		for _, c := range []uuid.UUID{q.c1, q.c2, e.c3} {
			e.denied[c] = !e.svc.CanReadRequestForTest(q.ctx, e.actor, c)
		}
		t.Run(sh.name, func(t *testing.T) {
			e.listAndGet(t)
			e.aggregates(t, sh.unrestraind)
			e.feed(t, sh.unrestraind)
			e.writes(t)
		})
	}
}

func (e *oracleEnv) listAndGet(t *testing.T) {
	q := e.q
	res, err := e.svc.ListRequests(q.ctx, e.actor, customers.RequestListQuery{First: 50})
	if err != nil && code(err) != "scope_too_complex" {
		t.Fatalf("list: %v", err)
	}
	for _, n := range res.Nodes {
		if e.denied[n.CustomerID] {
			t.Errorf("list returned a request of the denied customer %s", e.names[n.CustomerID])
		}
	}
	for id, c := range e.reqs {
		_, err := e.svc.GetRequest(q.ctx, e.actor, id)
		if e.denied[c] && err == nil {
			t.Errorf("get returned a request of the denied customer %s", e.names[c])
		}
		if !e.denied[c] && err != nil {
			t.Errorf("get refused a readable request of %s: %v", e.names[c], err)
		}
	}
	iss := q.issue(1)
	if fl, err := e.svc.ListRequests(q.ctx, e.actor, customers.RequestListQuery{First: 50, IssueID: &iss}); err == nil {
		for _, n := range fl.Nodes {
			if e.denied[n.CustomerID] {
				t.Errorf("the issue_id filter returned a denied customer's request")
			}
		}
	}
}

// aggregates: only an unrestricted plan reads them; every other shape is 403 and nothing of a denied customer appears.
func (e *oracleEnv) aggregates(t *testing.T, unrestricted bool) {
	q := e.q
	dem, derr := e.svc.GetIssueDemand(q.ctx, e.actor, q.issue(1).String())
	top, terr := e.svc.TopRequested(q.ctx, e.actor, customers.TopQuery{})
	raw, traw := jsonOf(t, dem), jsonOf(t, top)
	for c, name := range e.names {
		if e.denied[c] && strings.Contains(raw, name) {
			t.Errorf("issue demand names the denied customer %s", name)
		}
	}
	if unrestricted {
		if derr != nil || terr != nil {
			t.Errorf("an unrestricted reader must read aggregates: %v %v", derr, terr)
		}
		return
	}
	if httpStatus(derr) != "403" || httpStatus(terr) != "403" || strings.Contains(traw, `"issue_id"`) {
		t.Errorf("aggregates of a restricted plan: demand %v, top %v (want 403, 403, no rows)", derr, terr)
	}
}

// writes: the response shows a body only for a readable customer.
func (e *oracleEnv) writes(t *testing.T) {
	title := "x"
	for id, c := range e.reqs {
		up, err := e.svc.UpdateRequest(e.q.ctx, e.actor, customers.RequestUpdate{ID: id, Title: customers.Some(&title)})
		if err == nil && e.denied[c] && strings.Contains(jsonOf(t, up), `"body"`) {
			t.Errorf("the update response discloses a denied customer's body")
		}
	}
}

//go:build dbtest

package customers_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

func (q *reqRig) issue(n int) uuid.UUID { return uid2(q.ws, fmt.Sprintf("i%d", n)) }

func (q *reqRig) body(text string) *customers.RichText { return doc(text) }

func (q *reqRig) req(t *testing.T, who string, cust uuid.UUID, text string) uuid.UUID {
	t.Helper()
	r, err := q.svc.CreateRequest(q.ctx, q.actor(who), customers.RequestCreate{CustomerRef: cust.String(), Body: q.body(text)})
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	return r.ID
}

func (q *reqRig) link(t *testing.T, req uuid.UUID, n int) {
	t.Helper()
	if _, err := q.svc.LinkRequest(q.ctx, q.actor("admin"), req, q.issue(n).String()); err != nil {
		t.Fatalf("link %d: %v", n, err)
	}
}

// demand is the stored demand of issue n as "requests/customers/revenue" (no row: 0/0/0).
func (q *reqRig) demand(t *testing.T, n int) string {
	t.Helper()
	return q.ownerStr(t, `SELECT coalesce((SELECT demand_request_count || '/' || demand_customer_count || '/' || demand_revenue_cents FROM issue_support WHERE issue_id = $1), '0/0/0')`, q.issue(n))
}

// brute is the oracle: the rollup recomputed from the link rows in Go-side SQL of a different shape (correlated sub-selects), for every issue.
func (q *reqRig) brute(t *testing.T) string {
	t.Helper()
	return q.ownerStr(t, `SELECT coalesce(string_agg(i.id::text || '=' || (SELECT count(*) FROM customer_request_issues x JOIN customer_requests r ON r.id = x.request_id WHERE x.issue_id = i.id AND r.deleted_at IS NULL)
|| '/' || (SELECT count(DISTINCT x.customer_id) FROM customer_request_issues x JOIN customer_requests r ON r.id = x.request_id WHERE x.issue_id = i.id AND r.deleted_at IS NULL)
|| '/' || (SELECT coalesce(sum(c.arr_base_cents), 0) FROM customers c WHERE c.id IN (SELECT x.customer_id FROM customer_request_issues x JOIN customer_requests r ON r.id = x.request_id WHERE x.issue_id = i.id AND r.deleted_at IS NULL)), ',' ORDER BY i.id), '') FROM issues i WHERE i.workspace_id = $1`, q.ws)
}

func (q *reqRig) stored(t *testing.T) string {
	t.Helper()
	return q.ownerStr(t, `SELECT coalesce(string_agg(i.id::text || '=' || coalesce(s.demand_request_count, 0) || '/' || coalesce(s.demand_customer_count, 0) || '/' || coalesce(s.demand_revenue_cents, 0), ',' ORDER BY i.id), '')
FROM issues i LEFT JOIN issue_support s ON s.issue_id = i.id WHERE i.workspace_id = $1`, q.ws)
}

func (q *reqRig) same(t *testing.T, what string) {
	t.Helper()
	if a, b := q.stored(t), q.brute(t); a != b {
		t.Fatalf("%s: stored demand differs from the recomputation (lens %d/%d)\n got %.600s\nwant %.600s", what, len(a), len(b), a, b)
	}
}

func (q *reqRig) events(t *testing.T, typ string) int {
	t.Helper()
	return q.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = $2`, q.ws, typ)
}

func uid2(ws uuid.UUID, tag string) uuid.UUID {
	return uuid.MustParse(md5uuid(ws.String() + tag))
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// scopedSvc is a second service over the same database whose actor tag has a customer-scoped read grant (persona set of scopedReader).
func (q *reqRig) scopedSvc(t *testing.T, tag string, c uuid.UUID) *customers.Service {
	t.Helper()
	return q.cellsSvc(t, tag, []authz.Cell{cRead, scoped(customers.AtomRequestRead, c), scoped(customers.AtomRequestCreate, c)})
}

// cellsSvc is a second service over the same database whose actor tag holds exactly these cells (the real authorizer decides every read).
func (q *reqRig) cellsSvc(t *testing.T, tag string, cells []authz.Cell) *customers.Service {
	t.Helper()
	return q.personasSvc(t, map[string][]authz.Cell{tag: cells}, false)
}

// personasSvc is a second service over the same database with one internal member per persona tag; l1b adds the (pass-through) security-layer stand-in so issue
// reads work.
func (q *reqRig) personasSvc(t *testing.T, pp map[string][]authz.Cell, l1b bool) *customers.Service {
	t.Helper()
	for tag := range pp {
		q.owner(t, `ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES ('`+q.user(tag).String()+`', 'human', '`+tag+`-s-:WS:@example.test', 'u', now()) ON CONFLICT DO NOTHING;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at) VALUES (gen_random_uuid(), ':WS:', '`+q.user(tag).String()+`', 'internal', md5(':WS:' || 'r')::uuid, 'active', now()) ON CONFLICT DO NOTHING`)
	}
	az, ld := realAuth(q.ws, pp)
	layers := []visibility.LayerProvider{visibility.NewL1Teams(ld, nil), visibility.NewL1cOrg(nil), visibility.NewL2MemberType(nil, nil, nil), visibility.NewL3Permission(nil)}
	if l1b {
		layers = append(layers, l1bStub{})
	}
	vis := visibility.NewComposerWith(az, visibility.Options{Clock: clock.System(), Snapshots: ld}, layers...)
	svc, err := customers.New(q.h, az, vis, q.rig.entFor(), customers.PgStore{}, uuid.New, customers.Options{Ring: q.ring, Issues: q.iss, Demand: q.pub})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// hidingPersonaSvc is personasSvc whose composed issue.read predicate hides one issue (an L1b stand-in).
func (q *reqRig) hidingPersonaSvc(t *testing.T, pp map[string][]authz.Cell, hide uuid.UUID) *customers.Service {
	t.Helper()
	for tag := range pp {
		q.owner(t, `ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES ('`+q.user(tag).String()+`', 'human', '`+tag+`-s-:WS:@example.test', 'u', now()) ON CONFLICT DO NOTHING;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at) VALUES (gen_random_uuid(), ':WS:', '`+q.user(tag).String()+`', 'internal', md5(':WS:' || 'r')::uuid, 'active', now()) ON CONFLICT DO NOTHING`)
	}
	az, ld := realAuth(q.ws, pp)
	vis := visibility.NewComposerWith(az, visibility.Options{Clock: clock.System(), Snapshots: ld}, visibility.NewL1Teams(ld, nil), visibility.NewL1cOrg(nil),
		visibility.NewL2MemberType(nil, nil, nil), visibility.NewL3Permission(nil), hideStub{id: hide})
	svc, err := customers.New(q.h, az, vis, q.rig.entFor(), customers.PgStore{}, uuid.New, customers.Options{Ring: q.ring, Issues: q.iss, Demand: q.pub})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

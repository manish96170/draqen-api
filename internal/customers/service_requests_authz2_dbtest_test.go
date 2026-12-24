//go:build dbtest

package customers_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

func denyScoped(atom string, customer uuid.UUID) authz.Cell {
	c := scoped(atom, customer)
	c.Effect = "deny"
	return c
}

// walk lists every page the actor can reach and returns the request ids in order.
func (q *reqRig) walk2(t *testing.T, svc *customers.Service, tag string, first int) (ids []uuid.UUID) {
	t.Helper()
	after := ""
	for range 50 {
		res, err := svc.ListRequests(q.ctx, q.actor(tag), customers.RequestListQuery{First: first, After: after})
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range res.Nodes {
			ids = append(ids, n.ID)
		}
		if !res.PageInfo.HasNextPage || res.PageInfo.EndCursor == nil {
			return ids
		}
		after = *res.PageInfo.EndCursor
	}
	t.Fatal("too many pages")
	return nil
}

// oracle is the per-row decision of the real authorizer: the ids of the seeded requests the actor may read, newest first like the list.
func (q *reqRig) oracle(t *testing.T, svc *customers.Service, tag string) (want []uuid.UUID) {
	t.Helper()
	rows, err := q.ownerConn(t).Query(bg, `SELECT id, customer_id FROM customer_requests WHERE workspace_id = $1 AND deleted_at IS NULL ORDER BY created_at DESC, id DESC`, q.ws)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, c uuid.UUID
		if err = rows.Scan(&id, &c); err != nil {
			t.Fatal(err)
		}
		if svc.CanReadRequestForTest(q.ctx, q.actor(tag), c) {
			want = append(want, id)
		}
	}
	return want
}

// P1-1: whatever the shape of the grants, the list returns EXACTLY what the per-row authorizer allows (the authorizer is the only read decision).
func TestListRequestsEqualsThePerRowAuthorizerOracle(t *testing.T) {
	q := newReqRig(t, "ao1", nil)
	c3 := q.insertRaw(t, "Gamma", "")
	for i := range 4 {
		q.req(t, "admin", q.c1, "a"+itoaT(i))
		q.req(t, "admin", q.c2, "b"+itoaT(i))
		q.req(t, "admin", c3, "c"+itoaT(i))
	}
	shapes := map[string][]authz.Cell{
		"workspace allow, customer deny":      {cRead, cReq, denyScoped(customers.AtomRequestRead, q.c2)},
		"customer allow only":                 {cRead, scoped(customers.AtomRequestRead, q.c1)},
		"two customer allows":                 {cRead, scoped(customers.AtomRequestRead, q.c1), scoped(customers.AtomRequestRead, c3)},
		"allow all plus an own customer deny": {cRead, cReq, denyScoped(customers.AtomRequestRead, q.c1), denyScoped(customers.AtomRequestRead, c3)},
	}
	n := 0
	for name, cells := range shapes {
		n++
		tag := "oracle" + itoaT(n)
		svc := q.cellsSvc(t, tag, cells)
		want, got := q.oracle(t, svc, tag), q.walk2(t, svc, tag, 3)
		if !slices.Equal(want, got) {
			t.Errorf("%s: list returned %d requests, the per-row authorizer allows %d", name, len(got), len(want))
		}
	}
}

// P2-1: 2000 newer denied rows in front of an allowed one: the call is refused with the typed 422 scope_too_complex (never an empty page with no cursor, never a cursor
// that names a denied row); filtering by the readable customer works.
func TestListRefusesAScopeItCannotPageWithin2000Rows(t *testing.T) {
	q := newReqRig(t, "ao2", nil)
	q.bulkRequests(t, q.c1, "mine", 1)
	q.owner(t, `UPDATE customer_requests SET created_at = now() - interval '1 day'`)
	q.bulkRequests(t, q.c2, "theirs", 2001)
	svc := q.scopedSvc(t, "scoped", q.c1)
	_, err := svc.ListRequests(q.ctx, q.actor("scoped"), customers.RequestListQuery{First: 5})
	if httpStatus(err) != "422" || code(err) != "scope_too_complex" {
		t.Fatalf("got %v", err)
	}
	res, err := svc.ListRequests(q.ctx, q.actor("scoped"), customers.RequestListQuery{First: 5, CustomerRef: q.c1.String()})
	if err != nil || len(res.Nodes) != 1 {
		t.Fatalf("filtering by the readable customer: %v %d", err, len(res.Nodes))
	}
}

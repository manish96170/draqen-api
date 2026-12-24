//go:build dbtest

package customers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

// bulkRequests inserts n requests of customer c named "<tag>N" (owner SQL), newest last.
func (q *reqRig) bulkRequests(t *testing.T, c uuid.UUID, tag string, n int) {
	t.Helper()
	q.owner(t, `INSERT INTO customer_requests (id, workspace_id, customer_id, body_json, body_text, created_at) SELECT md5(':WS:`+tag+`' || g)::uuid, ':WS:', '`+c.String()+`',
'{"type":"doc"}', 'x', now() - (`+itoaT(n)+` - g || ' seconds')::interval FROM generate_series(1, `+itoaT(n)+`) g`)
}

// R1: a customer-scoped reader over a workspace full of other customers' requests is served by a SQL scope (customer_id = ANY(allowed)): the raw rows scanned
// equal the rows returned, not the workspace.
func TestScopedListScansOnlyAllowedRows(t *testing.T) {
	q := newReqRig(t, "s1", nil)
	q.bulkRequests(t, q.c2, "theirs", 3000)
	q.bulkRequests(t, q.c1, "mine", 5)
	svc := q.scopedSvc(t, "scoped", q.c1)
	scanned := 0
	svc.SetScanSeam(func(n int) { scanned += n })
	res, err := svc.ListRequests(q.ctx, q.actor("scoped"), customers.RequestListQuery{First: 3})
	if err != nil || len(res.Nodes) != 3 || !res.PageInfo.HasNextPage {
		t.Fatalf("%v %d %v", err, len(res.Nodes), res.PageInfo.HasNextPage)
	}
	if n := scanned; n > 3+1 {
		t.Fatalf("%d raw rows scanned for a page of 3 readable rows", n)
	}
}

// R4: the per-issue request list is not truncated at 250: 600 linked requests are all returned (cap 2000).
func TestIssueDemandReturnsEveryLinkedRequestUpToTheCap(t *testing.T) {
	q := newReqRig(t, "s4", nil)
	q.bulkRequests(t, q.c1, "m", 600)
	q.owner(t, `INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) SELECT ':WS:', md5(':WS:m' || g)::uuid, '`+q.issue(1).String()+`', '`+q.c1.String()+`' FROM generate_series(1, 600) g`)
	res, err := q.topSvc(t).GetIssueDemand(q.ctx, q.actor("admin"), q.issue(1).String())
	if err != nil || len(res.Requests) != 600 {
		t.Fatalf("%v %d requests", err, len(res.Requests))
	}
}

// R5: the requests of the issue demand view name their visible linked issues (the viewed issue at least), never an empty list.
func TestIssueDemandRequestsCarryTheirLinkedIssues(t *testing.T) {
	q := newReqRig(t, "s5", nil)
	q.link(t, q.req(t, "admin", q.c1, "a"), 1)
	res, err := q.topSvc(t).GetIssueDemand(q.ctx, q.actor("admin"), q.issue(1).String())
	if err != nil || len(res.Requests) != 1 || len(res.Requests[0].LinkedIssues) != 1 || res.Requests[0].LinkedIssues[0].ID != q.issue(1) {
		t.Fatalf("%v %+v", err, res.Requests)
	}
}

// R6: the minimal write view conforms to the contract schema RequestWriteResult: id and version always, the object fields absent (not null).
func TestMinimalWriteViewHasNoNullObjects(t *testing.T) {
	q := newReqRig(t, "s6", nil)
	cr, err := q.svc.CreateRequest(q.ctx, q.actor("writer"), customers.RequestCreate{CustomerRef: q.c1.String(), Body: q.body("b")})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	_ = json.Unmarshal([]byte(jsonOf(t, cr)), &m)
	for _, k := range []string{"body", "created_by", "title", "contact_id", "source_ref", "needs_priority"} {
		if _, ok := m[k]; ok {
			t.Errorf("minimal view serializes %q: %s", k, jsonOf(t, cr))
		}
	}
	if _, ok := m["id"]; !ok || strings.Contains(jsonOf(t, cr), "null") {
		t.Fatalf("minimal view: %s", jsonOf(t, cr))
	}
}

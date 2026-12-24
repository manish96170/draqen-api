//go:build dbtest

package customers_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// F1: create with issue_ids needs customer_request.link (an actor with create and issue.update but no link grant is refused, nothing is written).
func TestCreateWithIssueIDsNeedsTheLinkAtom(t *testing.T) {
	q := newReqRig(t, "r1a", nil)
	in := customers.RequestCreate{CustomerRef: q.c1.String(), Body: q.body("a"), IssueIDs: []string{q.issue(1).String()}}
	if _, err := q.svc.CreateRequest(q.ctx, q.actor("nolink"), in); httpStatus(err) != "403" {
		t.Fatalf("got %v", err)
	}
	if q.ownerInt(t, `SELECT count(*) FROM customer_requests WHERE workspace_id = $1`, q.ws) != 0 || q.ownerInt(t, `SELECT count(*) FROM customer_request_issues`) != 0 {
		t.Fatal("a refused create left rows")
	}
	in.IssueIDs = nil
	if _, err := q.svc.CreateRequest(q.ctx, q.actor("nolink"), in); err != nil {
		t.Fatalf("a create without links needs no link atom: %v", err)
	}
}

// F11: N initial links stage N distinct linked keys (and one created key).
func TestCreateWithManyIssuesStagesDistinctLinkedKeys(t *testing.T) {
	q := newReqRig(t, "r1k", nil)
	in := customers.RequestCreate{CustomerRef: q.c1.String(), Body: q.body("a"), IssueIDs: []string{q.issue(1).String(), q.issue(2).String(), q.issue(3).String()}}
	if _, err := q.svc.CreateRequest(q.ctx, q.actor("admin"), in); err != nil {
		t.Fatal(err)
	}
	if n := q.ownerInt(t, `SELECT count(DISTINCT idempotency_key) FROM outbox WHERE workspace_id = $1 AND type = 'customer_request.linked'`, q.ws); n != 3 {
		t.Fatalf("%d distinct linked keys, want 3", n)
	}
	if q.events(t, "customer_request.linked") != 3 || q.events(t, "customer_request.created") != 1 {
		t.Fatal("event counts")
	}
}

// F12: an archived (or merged) customer receives no request, with or without links; the guard takes the customer row FOR SHARE.
func TestCreateRefusesAnArchivedCustomer(t *testing.T) {
	q := newReqRig(t, "r1c", nil)
	q.owner(t, `UPDATE customers SET status = 'archived', archived_at = now() WHERE id = '`+q.c2.String()+`'`)
	_, err := q.svc.CreateRequest(q.ctx, q.actor("admin"), customers.RequestCreate{CustomerRef: q.c2.String(), Body: q.body("a")})
	if httpStatus(err) != "409" || code(err) != "customer_archived" {
		t.Fatalf("got %v", err)
	}
	q.owner(t, `UPDATE customers SET merged_into_customer_id = '`+q.c1.String()+`' WHERE id = '`+q.c2.String()+`'`)
	if _, err = q.svc.CreateRequest(q.ctx, q.actor("admin"), customers.RequestCreate{CustomerRef: q.c2.String(), Body: q.body("a")}); httpStatus(err) != "409" {
		t.Fatalf("merged: %v", err)
	}
}

// F4: the write responses are gated by the customer_request.read decision exactly like GET: an actor who may write but not read gets the minimal view.
func TestWriteResponsesAreGatedByTheReadDecision(t *testing.T) {
	q := newReqRig(t, "r1d", nil)
	cr, err := q.svc.CreateRequest(q.ctx, q.actor("writer"), customers.RequestCreate{CustomerRef: q.c1.String(), Body: q.body("secret body text")})
	if err != nil {
		t.Fatal(err)
	}
	title := "t"
	up, err := q.svc.UpdateRequest(q.ctx, q.actor("writer"), customers.RequestUpdate{ID: cr.ID, Title: customers.Some(&title)})
	if err != nil {
		t.Fatal(err)
	}
	if err = q.svc.DeleteRequest(q.ctx, q.actor("writer"), cr.ID); err != nil {
		t.Fatal(err)
	}
	rs, err := q.svc.RestoreRequest(q.ctx, q.actor("writer"), cr.ID)
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]customers.Request{"create": cr, "update": up, "restore": rs} {
		raw := jsonOf(t, v)
		if strings.Contains(raw, "secret body text") || strings.Contains(raw, `"title":"t"`) {
			t.Errorf("%s response discloses the request without customer_request.read: %s", name, raw)
		}
	}
	if _, err = q.svc.GetRequest(q.ctx, q.actor("writer"), cr.ID); httpStatus(err) == "200" {
		t.Fatal("fixture: the writer must not read")
	}
	full, err := q.svc.UpdateRequest(q.ctx, q.actor("admin"), customers.RequestUpdate{ID: cr.ID, Title: customers.Some(&title)})
	if err != nil || !strings.Contains(jsonOf(t, full), "secret body text") {
		t.Fatalf("a reader keeps the full view: %v", err)
	}
}

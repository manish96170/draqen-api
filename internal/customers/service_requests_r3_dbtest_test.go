//go:build dbtest

package customers_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// hideIssue puts an issue under a security level (the app role then cannot read it).
func (q *reqRig) hideIssue(t *testing.T, n int) {
	t.Helper()
	q.owner(t, `INSERT INTO security_levels (id, workspace_id, key, name, created_by_id) VALUES (md5(':WS:sl')::uuid, ':WS:', 'secret', '{"en":"S"}', '`+q.user("admin").String()+`') ON CONFLICT DO NOTHING;
ALTER TABLE issues DISABLE TRIGGER issues_security_guard; UPDATE issues SET security_level_id = md5(':WS:sl')::uuid WHERE id = '`+q.issue(n).String()+`'; ALTER TABLE issues ENABLE TRIGGER issues_security_guard`)
}

// F5: a linked issue the role cannot see AND that has no issue_support row cannot be locked: delete fails closed (typed error), mutates nothing. With its support row
// (which carries no security level) it IS locked and the rollup stays correct.
func TestDeleteWithAHiddenLinkedIssueFailsClosedOrLocksTheSupportRow(t *testing.T) {
	q := newReqRig(t, "r3a", nil)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	q.link(t, r, 2)
	q.hideIssue(t, 2)
	// round 2 (V3): an issue ROW the role cannot lock is never skipped, whatever its support row: the writer fails closed before any mutation
	if err := q.svc.DeleteRequest(q.ctx, q.actor("admin"), r); !isErr(err, customers.ErrIssueNotLockable) {
		t.Fatalf("got %v", err)
	}
	if q.demand(t, 1) != "1/1/1000" {
		t.Fatalf("a refused delete changed demand: %s", q.demand(t, 1))
	}
	r2 := q.req(t, "admin", q.c1, "b")
	q.owner(t, `INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) VALUES (':WS:', '`+r2.String()+`', '`+q.issue(5).String()+`', '`+q.c1.String()+`');
DELETE FROM issue_support WHERE issue_id = '`+q.issue(5).String()+`'`)
	q.hideIssue(t, 5)
	err := q.svc.DeleteRequest(q.ctx, q.actor("admin"), r2)
	if !isErr(err, customers.ErrIssueNotLockable) {
		t.Fatalf("got %v", err)
	}
	if q.ownerInt(t, `SELECT count(*) FROM customer_requests WHERE id = $1 AND deleted_at IS NULL`, r2) != 1 {
		t.Fatal("a refused delete mutated the request")
	}
}

// F6: out-of-order chained merges. B->C ran first (B's links are on C); A->B arrives later: A's links must land on C, the CURRENT target of B.
func TestMoveRequestLinksFollowsTheMergeChain(t *testing.T) {
	q := newReqRig(t, "r3b", nil)
	r1, r2 := q.req(t, "admin", q.c1, "a"), q.req(t, "admin", q.c2, "b")
	q.link(t, r1, 1)
	q.link(t, r2, 2)
	q.owner(t, `UPDATE issues SET merged_into_issue_id = '`+q.issue(3).String()+`' WHERE id = '`+q.issue(2).String()+`'`)
	if err := q.svc.MoveRequestLinks(q.ctx, q.ws, q.issue(2), q.issue(3)); err != nil {
		t.Fatal(err)
	}
	if err := q.svc.MoveRequestLinks(q.ctx, q.ws, q.issue(1), q.issue(2)); err != nil {
		t.Fatal(err)
	}
	if q.demand(t, 3) != "2/2/1250" || q.demand(t, 2) != "0/0/0" || q.demand(t, 1) != "0/0/0" {
		t.Fatalf("%s %s %s", q.demand(t, 1), q.demand(t, 2), q.demand(t, 3))
	}
	q.same(t, "chain")
}

// A cycle in the merge data (never valid) is refused, not looped on.
func TestMoveRequestLinksRefusesAMergeCycle(t *testing.T) {
	q := newReqRig(t, "r3c", nil)
	q.owner(t, `UPDATE issues SET merged_into_issue_id = '`+q.issue(3).String()+`' WHERE id = '`+q.issue(2).String()+`';
UPDATE issues SET merged_into_issue_id = '`+q.issue(2).String()+`' WHERE id = '`+q.issue(3).String()+`'`)
	if err := q.svc.MoveRequestLinks(q.ctx, q.ws, q.issue(1), q.issue(2)); !isErr(err, customers.ErrBadDemand) {
		t.Fatalf("got %v", err)
	}
}

// F8: assigning a contact locks the CONTACT row before the request row. A concurrent hard delete of that contact never deadlocks and never surfaces a raw FK error:
// the update is a typed 422. (The deadlock the review describes needs the deleter to want the request row, which it does only for requests that reference the
// contact; the reproduction below is the nearest interleaving and shows the raw foreign-key failure.)
func TestAssigningAContactBeingDeletedIsATyped422(t *testing.T) {
	q := newReqRig(t, "r3d", nil)
	l := newLockRigWith(t, q.rig)
	q.owner(t, `INSERT INTO customer_contacts (id, workspace_id, customer_id, email, status) VALUES (md5(':WS:ct')::uuid, ':WS:', '`+q.c1.String()+`', 'x@example.test', 'active')`)
	r := q.req(t, "admin", q.c1, "a")
	ct := uid2(q.ws, "ct")
	q.svc.SetTxRetry(-1)
	l.exec(t, `BEGIN`)
	l.exec(t, `DELETE FROM customer_contacts WHERE id = $1`, ct)
	var wg sync.WaitGroup
	var err error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err = q.svc.UpdateRequest(deadline(t, q.rig), q.actor("admin"), customers.RequestUpdate{ID: r, ContactID: customers.Some(&ct)})
	}()
	l.waiters(t, 1)
	l.exec(t, `COMMIT`)
	wg.Wait()
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Status != 422 {
		t.Fatalf("want a typed 422, got %v", err)
	}
}

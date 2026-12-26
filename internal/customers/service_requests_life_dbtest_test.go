//go:build dbtest

package customers_test

import (
	"sync"
	"testing"
)

func TestDeleteUnlinksAndRestoreRelinksOnlyLiveIssues(t *testing.T) {
	q := newReqRig(t, "lf1", nil)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	q.link(t, r, 2)
	if err := q.svc.DeleteRequest(q.ctx, q.actor("admin"), r); err != nil {
		t.Fatal(err)
	}
	if q.demand(t, 1) != "0/0/0" || q.demand(t, 2) != "0/0/0" {
		t.Fatalf("delete left demand %s %s", q.demand(t, 1), q.demand(t, 2))
	}
	if q.ownerInt(t, `SELECT count(*) FROM customer_request_issues WHERE request_id = $1`, r) != 2 {
		t.Fatal("links of a soft-deleted request must stay as inactive rows")
	}
	q.owner(t, `UPDATE issues SET deleted_at = now() WHERE id = '`+q.issue(2).String()+`'`)
	got, err := q.svc.RestoreRequest(q.ctx, q.actor("admin"), r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 3 || q.demand(t, 1) != "1/1/1000" || q.demand(t, 2) != "0/0/0" {
		t.Fatalf("version %d, demand %s %s", got.Version, q.demand(t, 1), q.demand(t, 2))
	}
	if q.ownerInt(t, `SELECT count(*) FROM customer_request_issues WHERE request_id = $1`, r) != 1 {
		t.Fatal("the link to the deleted issue was kept")
	}
	if q.events(t, "customer_request.deleted") != 1 {
		t.Fatal("delete event")
	}
}

func TestRestoreAfterThirtyDaysIsNotFound(t *testing.T) {
	q := newReqRig(t, "lf2", nil)
	r := q.req(t, "admin", q.c1, "a")
	if err := q.svc.DeleteRequest(q.ctx, q.actor("admin"), r); err != nil {
		t.Fatal(err)
	}
	q.owner(t, `UPDATE customer_requests SET deleted_at = now() - interval '31 days'`)
	if _, err := q.svc.RestoreRequest(q.ctx, q.actor("admin"), r); httpStatus(err) != "404" {
		t.Fatalf("got %v", err)
	}
	if err := q.svc.DeleteRequest(q.ctx, q.actor("admin"), r); httpStatus(err) != "404" {
		t.Fatalf("a deleted request is gone for delete: %v", err)
	}
}

func TestRestoreRechecksTheIssueLimit(t *testing.T) {
	q := newReqRig(t, "lf3", nil)
	q.owner(t, `INSERT INTO customer_requests (id, workspace_id, customer_id, body_json, body_text) SELECT md5(':WS:r' || g)::uuid, ':WS:', '`+q.c1.String()+`', '{}', 'x' FROM generate_series(1, 2000) g;
INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) SELECT ':WS:', md5(':WS:r' || g)::uuid, md5(':WS:i1')::uuid, '`+q.c1.String()+`' FROM generate_series(1, 2000) g`)
	r := q.req(t, "admin", q.c2, "z")
	q.owner(t, `INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) VALUES (':WS:', '`+r.String()+`', md5(':WS:i1')::uuid, '`+q.c2.String()+`');
UPDATE customer_requests SET deleted_at = now() WHERE id = '`+r.String()+`'`)
	if _, err := q.svc.RestoreRequest(q.ctx, q.actor("admin"), r); code(err) != "link_limit" {
		t.Fatalf("got %v", err)
	}
}

// delete/link: the delete pre-reads the links, a link slips in between its read and its lock (the held request row); the delete notices the grown set and retries in
// a fresh transaction, so the link's demand is removed too.
func TestInterleaveDeleteAndLink(t *testing.T) {
	q := newReqRig(t, "lf4", nil)
	l := newLockRigWith(t, q.rig)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customer_requests WHERE id = $1 FOR UPDATE`, r)
	var wg sync.WaitGroup
	var derr, lerr error
	wg.Add(2)
	go func() { defer wg.Done(); derr = q.svc.DeleteRequest(deadline(t, q.rig), q.actor("admin"), r) }()
	go func() {
		defer wg.Done()
		_, lerr = q.svc.LinkRequest(deadline(t, q.rig), q.actor("admin"), r, q.issue(2).String())
	}()
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	if derr != nil {
		t.Fatal(derr)
	}
	if lerr != nil && httpStatus(lerr) != "404" {
		t.Fatalf("link after delete: %v", lerr)
	}
	if q.demand(t, 1) != "0/0/0" || q.demand(t, 2) != "0/0/0" {
		t.Fatalf("a deleted request still counts: %s %s", q.demand(t, 1), q.demand(t, 2))
	}
	q.same(t, "delete/link")
}

// restore/link: a link of the still-deleted request is the 404 of a missing one (no wait, no state); restore waits for the held request row; after it commits
// the same link succeeds, and the rollup equals the recomputation.
func TestInterleaveRestoreAndLink(t *testing.T) {
	q := newReqRig(t, "lf5", nil)
	l := newLockRigWith(t, q.rig)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	if err := q.svc.DeleteRequest(q.ctx, q.actor("admin"), r); err != nil {
		t.Fatal(err)
	}
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customer_requests WHERE id = $1 FOR UPDATE`, r)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := q.svc.RestoreRequest(deadline(t, q.rig), q.actor("admin"), r); err != nil {
			t.Error(err)
		}
	}()
	l.waiters(t, 1)
	if _, err := q.svc.LinkRequest(deadline(t, q.rig), q.actor("admin"), r, q.issue(2).String()); httpStatus(err) != "404" {
		t.Fatalf("link while deleted: %v", err)
	}
	l.exec(t, `COMMIT`)
	wg.Wait()
	q.link(t, r, 2)
	q.same(t, "restore/link")
}

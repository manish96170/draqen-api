//go:build dbtest

package customers_test

import (
	"sync"
	"testing"

	"github.com/google/uuid"
)

// bulkIssues adds n more issues (numbers 100+) to the SUM team; bulkLinks links request to the first n of them directly (owner SQL).
func (q *reqRig) bulkIssues(t *testing.T, n int) {
	t.Helper()
	q.owner(t, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key)
SELECT md5(':WS:b' || g)::uuid, ':WS:', md5(':WS:t')::uuid, 100 + g, md5(':WS:it')::uuid, 'b' || g, md5(':WS:st-started')::uuid, 'started', 'b' || g FROM generate_series(1, `+itoaT(n)+`) g`)
}

func (q *reqRig) bulk(n int) uuid.UUID { return uid2(q.ws, "b"+itoaT(n)) }

func (q *reqRig) linkBulk(t *testing.T, req uuid.UUID, n int) {
	t.Helper()
	q.owner(t, `INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) SELECT ':WS:', '`+req.String()+`', md5(':WS:b' || g)::uuid, r.customer_id
FROM generate_series(1, `+itoaT(n)+`) g, customer_requests r WHERE r.id = '`+req.String()+`'`)
}

func TestRequestAtFiftyIssuesRefusesTheNext(t *testing.T) {
	q := newReqRig(t, "lim1", nil)
	q.bulkIssues(t, 60)
	r := q.req(t, "admin", q.c1, "a")
	q.linkBulk(t, r, 50)
	_, err := q.svc.LinkRequest(q.ctx, q.actor("admin"), r, q.bulk(51).String())
	if httpStatus(err) != "422" || code(err) != "link_limit" {
		t.Fatalf("got %v", err)
	}
	if _, err = q.svc.LinkRequest(q.ctx, q.actor("admin"), r, q.bulk(7).String()); err != nil {
		t.Fatalf("a duplicate at the limit must stay 200: %v", err)
	}
}

func TestIssueAtTwoThousandRequestsRefusesTheNext(t *testing.T) {
	q := newReqRig(t, "lim2", nil)
	q.owner(t, `INSERT INTO customer_requests (id, workspace_id, customer_id, body_json, body_text) SELECT md5(':WS:r' || g)::uuid, ':WS:', '`+q.c1.String()+`', '{}', 'x' FROM generate_series(1, 2000) g;
INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) SELECT ':WS:', md5(':WS:r' || g)::uuid, md5(':WS:i1')::uuid, '`+q.c1.String()+`' FROM generate_series(1, 2000) g`)
	extra := q.req(t, "admin", q.c2, "z")
	if _, err := q.svc.LinkRequest(q.ctx, q.actor("admin"), extra, q.issue(1).String()); code(err) != "link_limit" {
		t.Fatalf("got %v", err)
	}
	q.owner(t, `UPDATE customer_requests SET deleted_at = now() WHERE id = md5(':WS:r1')::uuid`)
	if _, err := q.svc.LinkRequest(q.ctx, q.actor("admin"), extra, q.issue(1).String()); err != nil {
		t.Fatalf("a deleted request frees a slot: %v", err)
	}
}

// Link/link at the request limit: two links of different issues race for the last of 50 slots; the request row lock serialises them, exactly one wins.
func TestInterleaveLinkLinkAtTheRequestLimit(t *testing.T) {
	q := newReqRig(t, "il1", nil)
	l := newLockRigWith(t, q.rig)
	q.bulkIssues(t, 60)
	r := q.req(t, "admin", q.c1, "a")
	q.linkBulk(t, r, 49)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customer_requests WHERE id = $1 FOR UPDATE`, r)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, n := range []int{1, 2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := q.svc.LinkRequest(deadline(t, q.rig), q.actor("admin"), r, q.issue(n).String())
			errs <- err
		}()
	}
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	close(errs)
	ok, lim := 0, 0
	for err := range errs {
		switch code(err) {
		case "link_limit":
			lim++
		default:
			if err == nil {
				ok++
			}
		}
	}
	if ok != 1 || lim != 1 || q.ownerInt(t, `SELECT count(*) FROM customer_request_issues WHERE request_id = $1`, r) != 50 || q.events(t, "customer_request.linked") != 1 {
		t.Fatalf("ok %d, limit %d", ok, lim)
	}
	if q.demand(t, 1) == "0/0/0" && q.demand(t, 2) == "0/0/0" {
		t.Fatal("the winner left no demand")
	}
}

// Link/link of the SAME pair: both pass the pre-checks, the locks serialise; one inserts and emits, the other sees the pair under the lock: 200, no event.
func TestInterleaveDuplicateLinkEmitsOnce(t *testing.T) {
	q := newReqRig(t, "il2", nil)
	l := newLockRigWith(t, q.rig)
	r := q.req(t, "admin", q.c1, "a")
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customer_requests WHERE id = $1 FOR UPDATE`, r)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := q.svc.LinkRequest(deadline(t, q.rig), q.actor("admin"), r, q.issue(1).String()); err != nil {
				t.Error(err)
			}
		}()
	}
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	if q.events(t, "customer_request.linked") != 1 || q.demand(t, 1) != "1/1/1000" {
		t.Fatalf("events %d, demand %s", q.events(t, "customer_request.linked"), q.demand(t, 1))
	}
}

// Unlink/link of one pair under one request lock: the final state equals the serial order, the rollup equals the recomputation.
func TestInterleaveUnlinkAndLinkConverge(t *testing.T) {
	q := newReqRig(t, "il3", nil)
	l := newLockRigWith(t, q.rig)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customer_requests WHERE id = $1 FOR UPDATE`, r)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = q.svc.UnlinkRequest(deadline(t, q.rig), q.actor("admin"), r, q.issue(1).String())
	}()
	go func() {
		defer wg.Done()
		_, _ = q.svc.LinkRequest(deadline(t, q.rig), q.actor("admin"), r, q.issue(2).String())
	}()
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	q.same(t, "unlink/link")
	if q.ownerInt(t, `SELECT count(*) FROM customer_request_issues WHERE request_id = $1 AND issue_id = $2`, r, q.issue(2)) != 1 {
		t.Fatal("link lost")
	}
}

//go:build dbtest

package customers_test

import (
	"sync"
	"testing"

	"github.com/google/uuid"
)

func TestMoveRequestLinksDropsDuplicatesAndRecomputesBoth(t *testing.T) {
	q := newReqRig(t, "mg1", nil)
	r1, r2 := q.req(t, "admin", q.c1, "a"), q.req(t, "admin", q.c2, "b")
	q.link(t, r1, 1)
	q.link(t, r2, 1)
	q.link(t, r1, 2)
	if err := q.svc.MoveRequestLinks(q.ctx, q.ws, q.issue(1), q.issue(2)); err != nil {
		t.Fatal(err)
	}
	if q.demand(t, 1) != "0/0/0" || q.demand(t, 2) != "2/2/1250" {
		t.Fatalf("source %s target %s", q.demand(t, 1), q.demand(t, 2))
	}
	if n := q.ownerInt(t, `SELECT count(*) FROM customer_request_issues`); n != 2 {
		t.Fatalf("%d links, want (r1,2) and (r2,2)", n)
	}
	q.same(t, "after the move")
}

// A second run, a late event and a chained merge (A into B, then B into C) are idempotent and lose no link.
func TestMoveRequestLinksIsIdempotentAndChainsLoseNothing(t *testing.T) {
	q := newReqRig(t, "mg2", nil)
	r1, r2 := q.req(t, "admin", q.c1, "a"), q.req(t, "admin", q.c2, "b")
	q.link(t, r1, 1)
	q.link(t, r2, 2)
	for range 2 {
		if err := q.svc.MoveRequestLinks(q.ctx, q.ws, q.issue(1), q.issue(2)); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.svc.MoveRequestLinks(q.ctx, q.ws, q.issue(2), q.issue(3)); err != nil {
		t.Fatal(err)
	}
	if err := q.svc.MoveRequestLinks(q.ctx, q.ws, q.issue(1), q.issue(3)); err != nil {
		t.Fatal(err)
	}
	if q.demand(t, 3) != "2/2/1250" || q.demand(t, 1) != "0/0/0" || q.demand(t, 2) != "0/0/0" {
		t.Fatalf("%s %s %s", q.demand(t, 1), q.demand(t, 2), q.demand(t, 3))
	}
	q.same(t, "after the chain")
}

// The 2000 limit applies at link time only: a merge may exceed it and must not lose links (pending product ruling).
func TestMergeMayExceedTheIssueLimitAndKeepsEveryLink(t *testing.T) {
	q := newReqRig(t, "mg3", nil)
	q.owner(t, `INSERT INTO customer_requests (id, workspace_id, customer_id, body_json, body_text) SELECT md5(':WS:r' || g)::uuid, ':WS:', '`+q.c1.String()+`', '{}', 'x' FROM generate_series(1, 2001) g;
INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) SELECT ':WS:', md5(':WS:r' || g)::uuid, CASE WHEN g <= 1000 THEN md5(':WS:i1')::uuid ELSE md5(':WS:i2')::uuid END, '`+q.c1.String()+`' FROM generate_series(1, 2001) g`)
	if err := q.svc.MoveRequestLinks(q.ctx, q.ws, q.issue(1), q.issue(2)); err != nil {
		t.Fatal(err)
	}
	if q.demand(t, 2) != "2001/1/1000" {
		t.Fatalf("%s", q.demand(t, 2))
	}
}

// merge/link: a link to the source that races the merge move ends on one of the two issues; the rollup equals the recomputation and nothing is lost.
func TestInterleaveMergeAndLink(t *testing.T) {
	q := newReqRig(t, "mg4", nil)
	l := newLockRigWith(t, q.rig)
	r1, r2 := q.req(t, "admin", q.c1, "a"), q.req(t, "admin", q.c2, "b")
	q.link(t, r1, 1)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM issue_support WHERE issue_id = $1 FOR UPDATE`, q.issue(1))
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _ = q.svc.MoveRequestLinks(deadline(t, q.rig), q.ws, q.issue(1), q.issue(2)) }()
	go func() {
		defer wg.Done()
		_, _ = q.svc.LinkRequest(deadline(t, q.rig), q.actor("admin"), r2, q.issue(1).String())
	}()
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	q.same(t, "merge/link")
	if q.ownerInt(t, `SELECT count(*) FROM customer_request_issues`) != 2 {
		t.Fatal("a link was lost")
	}
}

// merge/delete: deleting a request that the merge moves; whatever the order, the deleted request counts nowhere.
func TestInterleaveMergeAndDelete(t *testing.T) {
	q := newReqRig(t, "mg5", nil)
	l := newLockRigWith(t, q.rig)
	r1 := q.req(t, "admin", q.c1, "a")
	q.link(t, r1, 1)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM issue_support WHERE issue_id = $1 FOR UPDATE`, q.issue(1))
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _ = q.svc.MoveRequestLinks(deadline(t, q.rig), q.ws, q.issue(1), q.issue(2)) }()
	go func() { defer wg.Done(); _ = q.svc.DeleteRequest(deadline(t, q.rig), q.actor("admin"), r1) }()
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	if q.demand(t, 1) != "0/0/0" || q.demand(t, 2) != "0/0/0" {
		t.Fatalf("%s %s", q.demand(t, 1), q.demand(t, 2))
	}
	q.same(t, "merge/delete")
}

// A team move changes no demand value: recomputing the moved issue leaves every column and the issue untouched.
func TestMoveEventRecomputeChangesNothing(t *testing.T) {
	q := newReqRig(t, "mg6", nil)
	r1 := q.req(t, "admin", q.c1, "a")
	q.link(t, r1, 1)
	before := q.stored(t)
	if err := q.svc.RecomputeIssues(q.ctx, q.ws, []uuid.UUID{q.issue(1)}); err != nil {
		t.Fatal(err)
	}
	if q.stored(t) != before {
		t.Fatal("a recompute without a change moved a value")
	}
}

// issue_support.updated_at is NOT assigned by the rollup; its touch trigger moves it on an actual change only (recorded behaviour).
func TestRollupTouchesUpdatedAtOnlyOnAChange(t *testing.T) {
	q := newReqRig(t, "mg7", nil)
	r1 := q.req(t, "admin", q.c1, "a")
	q.link(t, r1, 1)
	at := q.ownerStr(t, `SELECT updated_at::text FROM issue_support WHERE issue_id = $1`, q.issue(1))
	if err := q.svc.RecomputeIssues(q.ctx, q.ws, []uuid.UUID{q.issue(1)}); err != nil {
		t.Fatal(err)
	}
	if now := q.ownerStr(t, `SELECT updated_at::text FROM issue_support WHERE issue_id = $1`, q.issue(1)); now != at {
		t.Fatalf("an unchanged recompute moved updated_at: %s -> %s", at, now)
	}
}

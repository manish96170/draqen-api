//go:build dbtest

package customers_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

type runRec struct {
	progress int
	cancel   context.CancelFunc
	after    int // cancel after this many Progress calls (0: never)
}

func (rr *runRec) run(ws uuid.UUID, p any) jobs.Run {
	b, _ := json.Marshal(p)
	return jobs.Run{ID: uuid.New(), Workspace: ws, Payload: b, Progress: func(int, int) {
		rr.progress++
		if rr.after > 0 && rr.progress >= rr.after && rr.cancel != nil {
			rr.cancel()
		}
	}}
}

func (q *reqRig) job() customers.DemandReconcileJob { return customers.DemandReconcileJob{DB: q.h} }

// drift writes wrong demand values as the owner, to be repaired by the job.
func (q *reqRig) drift(t *testing.T) {
	t.Helper()
	q.owner(t, `INSERT INTO issue_support (workspace_id, issue_id, team_id) SELECT workspace_id, id, team_id FROM issues ON CONFLICT DO NOTHING;
UPDATE issue_support SET demand_request_count = 7, demand_customer_count = 7, demand_revenue_cents = 7 WHERE issue_id IN (md5(':WS:i1')::uuid, md5(':WS:i2')::uuid, md5(':WS:i3')::uuid)`)
}

func TestReconcileRepairsDriftAndReportsCommittedRowsOnly(t *testing.T) {
	q := newReqRig(t, "rc1", nil)
	r1 := q.req(t, "admin", q.c1, "a")
	q.link(t, r1, 1)
	q.drift(t)
	var written, restricted int
	j := q.job()
	j.Report = func(w, r int) { written, restricted = w, r }
	rr := &runRec{}
	if err := j.Run(q.ctx, rr.run(q.ws, map[string]string{"trigger": "nightly"})); err != nil {
		t.Fatal(err)
	}
	q.same(t, "after reconcile")
	if written != 3 || restricted != 0 || rr.progress == 0 {
		t.Fatalf("written %d restricted %d progress calls %d (want 3: issues 1 corrected, 2 and 3 zeroed)", written, restricted, rr.progress)
	}
	if q.events(t, "customer_demand.recomputed") != 1 {
		t.Fatal("the run that changed rows stages customer_demand.recomputed")
	}
	if err := j.Run(q.ctx, rr.run(q.ws, map[string]string{"trigger": "nightly"})); err != nil {
		t.Fatal(err)
	}
	if q.events(t, "customer_demand.recomputed") != 1 {
		t.Fatal("a run that changed nothing stages no event")
	}
}

// ARR change then reconcile converges: the customer's ARR base changes, the targeted run (customer_id) repairs only that customer's issues.
func TestARRChangeThenTargetedReconcileConverges(t *testing.T) {
	q := newReqRig(t, "rc2", nil)
	r1, r2 := q.req(t, "admin", q.c1, "a"), q.req(t, "admin", q.c2, "b")
	q.link(t, r1, 1)
	q.link(t, r2, 2)
	q.owner(t, `UPDATE customers SET arr_cents = 5000, arr_base_cents = 5000 WHERE id = '`+q.c1.String()+`'`)
	if q.demand(t, 1) != "1/1/1000" {
		t.Fatal("fixture")
	}
	if err := q.job().Run(q.ctx, (&runRec{}).run(q.ws, map[string]string{"trigger": "arr_change", "customer_id": q.c1.String()})); err != nil {
		t.Fatal(err)
	}
	if q.demand(t, 1) != "1/1/5000" || q.demand(t, 2) != "1/1/250" {
		t.Fatalf("%s %s", q.demand(t, 1), q.demand(t, 2))
	}
	q.same(t, "targeted")
}

// A skipped (locked) support row is retried once more and then ErrDemandRetryLater; the free rows of the page are applied and kept.
func TestReconcileSkippedLocksRetryThenTypedError(t *testing.T) {
	q := newReqRig(t, "rc3", nil)
	r1 := q.req(t, "admin", q.c1, "a")
	q.link(t, r1, 1)
	q.link(t, r1, 2)
	q.owner(t, `UPDATE issue_support SET demand_request_count = 9 WHERE issue_id IN (md5(':WS:i1')::uuid, md5(':WS:i2')::uuid)`)
	cn := q.ownerConn(t)
	tx, err := cn.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(bg) }()
	if _, err = tx.Exec(bg, `SELECT 1 FROM issue_support WHERE issue_id = $1 FOR UPDATE`, q.issue(2)); err != nil {
		t.Fatal(err)
	}
	passes := 0
	j := q.job()
	j.BeforeRetry = func(int) { passes++ }
	err = j.Run(q.ctx, (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"}))
	if !isErr(err, customers.ErrDemandRetryLater) || passes != customers.DemandRetryPasses {
		t.Fatalf("err %v passes %d", err, passes)
	}
	if q.demand(t, 1) != "1/1/1000" || q.demand(t, 2) != "9/1/1000" {
		t.Fatalf("free row not applied or locked row changed: %s %s", q.demand(t, 1), q.demand(t, 2))
	}
	_ = tx.Rollback(bg)
	if err = j.Run(q.ctx, (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"})); err != nil {
		t.Fatal(err)
	}
	q.same(t, "after the lock was released")
}

// The claim is renewed per page AND per retry chunk, and a cancelled context stops further writes.
func TestReconcileRenewsTheClaimPerPageAndStopsOnCancel(t *testing.T) {
	q := newReqRig(t, "rc4", nil)
	q.bulkIssues(t, 10)
	r := q.req(t, "admin", q.c1, "a")
	q.linkBulk(t, r, 10)
	q.owner(t, `INSERT INTO issue_support (workspace_id, issue_id, team_id) SELECT workspace_id, id, team_id FROM issues ON CONFLICT DO NOTHING`)
	j := q.job()
	j.Batch = 3
	rr := &runRec{}
	if err := j.Run(q.ctx, rr.run(q.ws, map[string]string{"trigger": "nightly"})); err != nil {
		t.Fatal(err)
	}
	if rr.progress != 4 {
		t.Fatalf("10 issues in pages of 3 renew the claim 4 times, got %d", rr.progress)
	}
	q.owner(t, `UPDATE issue_support SET demand_request_count = 5`)
	ctx, cancel := context.WithCancel(q.ctx)
	defer cancel()
	cr := &runRec{cancel: cancel, after: 1}
	err := j.Run(ctx, cr.run(q.ws, map[string]string{"trigger": "nightly"}))
	if err == nil || ctx.Err() == nil {
		t.Fatalf("a cancelled claim must stop the job: %v", err)
	}
	if n := q.ownerInt(t, `SELECT count(*) FROM issue_support WHERE demand_request_count = 5`); n != 8 && n != 7 && n < 5 {
		t.Fatalf("the pages after the cancel were written: %d rows still drifted", n)
	}
	if cr.progress != 1 {
		t.Fatalf("no further page after the cancel: %d renewals", cr.progress)
	}
}

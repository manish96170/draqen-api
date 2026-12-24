//go:build dbtest

package customers_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// Restricted issues are invisible to the job role (QD-14, lane A): they are skipped and REPORTED, never zeroed from an incomplete scan.
func TestReconcileReportsRestrictedIssuesAndNeverZeroesThem(t *testing.T) {
	q := newReqRig(t, "rc6", nil)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	q.link(t, r, 5)
	q.owner(t, `INSERT INTO security_levels (id, workspace_id, key, name, created_by_id) VALUES (md5(':WS:sl')::uuid, ':WS:', 'secret', '{"en":"S"}', '`+q.user("admin").String()+`');
ALTER TABLE issues DISABLE TRIGGER issues_security_guard; UPDATE issues SET security_level_id = md5(':WS:sl')::uuid WHERE id = '`+q.issue(5).String()+`'; ALTER TABLE issues ENABLE TRIGGER issues_security_guard;
UPDATE issue_support SET demand_request_count = 4 WHERE issue_id = '`+q.issue(5).String()+`'`)
	var restricted int
	j := q.job()
	j.Report = func(_, r int) { restricted = r }
	if err := j.Run(q.ctx, (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"})); err != nil {
		t.Fatal(err)
	}
	if restricted != 1 {
		t.Fatalf("restricted reported %d", restricted)
	}
	if got := q.demand(t, 5); got != "4/1/1000" {
		t.Fatalf("the restricted issue was rewritten: %s", got)
	}
	if q.demand(t, 1) != "1/1/1000" {
		t.Fatal("the visible issue was not repaired")
	}
}

func TestReconcileHandlesAChunkOfTwoThousandIssues(t *testing.T) {
	q := newReqRig(t, "rc7", nil)
	q.bulkIssues(t, 2000)
	r := q.req(t, "admin", q.c1, "a")
	q.owner(t, `INSERT INTO customer_requests (id, workspace_id, customer_id, body_json, body_text) SELECT md5(':WS:q' || g)::uuid, ':WS:', '`+q.c1.String()+`', '{}', 'x' FROM generate_series(1, 40) g;
INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) SELECT ':WS:', md5(':WS:q' || (g % 40 + 1))::uuid, md5(':WS:b' || g)::uuid, '`+q.c1.String()+`' FROM generate_series(1, 2000) g`)
	_ = r
	var written int
	j := q.job()
	j.Report = func(w, _ int) { written = w }
	rr := &runRec{}
	if err := j.Run(q.ctx, rr.run(q.ws, map[string]string{"trigger": "nightly"})); err != nil {
		t.Fatal(err)
	}
	if written != 2000 || rr.progress != 1 {
		t.Fatalf("written %d, pages %d", written, rr.progress)
	}
	q.same(t, "2000 issues")
}

func TestReconcileRefusesABadJob(t *testing.T) {
	q := newReqRig(t, "rc8", nil)
	if err := q.job().Run(q.ctx, jobs.Run{}); !isErr(err, customers.ErrBadDemand) {
		t.Fatal(err)
	}
	if err := q.job().Run(q.ctx, jobs.Run{Workspace: q.ws, Payload: []byte(`{`)}); !isErr(err, customers.ErrBadDemand) {
		t.Fatal(err)
	}
}

func TestReconcileRetryChunksRenewAndCheckTheContext(t *testing.T) {
	q := newReqRig(t, "rc5", nil)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	q.link(t, r, 2)
	q.link(t, r, 3)
	q.owner(t, `UPDATE issue_support SET demand_request_count = 9`)
	tx, err := q.ownerConn(t).Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(bg) }()
	if _, err = tx.Exec(bg, `SELECT 1 FROM issue_support WHERE issue_id = ANY($1) FOR UPDATE`, []uuid.UUID{q.issue(1), q.issue(2), q.issue(3)}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(q.ctx)
	defer cancel()
	j := q.job()
	j.Batch = 1
	rr := &runRec{}
	j.BeforeRetry = func(pass int) {
		if pass == 0 {
			rr.cancel, rr.after = cancel, rr.progress+1
		}
	}
	err = j.Run(ctx, rr.run(q.ws, map[string]string{"trigger": "nightly"}))
	if err == nil || isErr(err, customers.ErrDemandRetryLater) {
		t.Fatalf("a cancel inside the retry pass must surface the context error: %v", err)
	}
}

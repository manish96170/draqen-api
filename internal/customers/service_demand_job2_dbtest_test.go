//go:build dbtest

package customers_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/db"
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

// countDB counts the transactions a job begins, so a missing ctx.Err() check is visible even though the driver also refuses a cancelled context.
type countDB struct {
	db.DB
	n       int
	onBegin func(n int)
}

func (c *countDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	c.n++
	if c.onBegin != nil {
		c.onBegin(c.n)
	}
	return c.DB.WithTx(ctx, o, fn)
}

// After the claim is lost (the context is cancelled once page 1 committed) the job begins NO further transaction, in the page loop.
func TestReconcileBeginsNoTransactionAfterCancelInThePageLoop(t *testing.T) {
	q := newReqRig(t, "rc9", nil)
	q.bulkIssues(t, 6)
	r := q.req(t, "admin", q.c1, "a")
	q.linkBulk(t, r, 6)
	ctx, cancel := context.WithCancel(q.ctx)
	defer cancel()
	c := &countDB{DB: q.h}
	j := customers.DemandReconcileJob{DB: c, Batch: 2}
	rr := &runRec{cancel: cancel, after: 1}
	if err := j.Run(ctx, rr.run(q.ws, map[string]string{"trigger": "nightly"})); err == nil {
		t.Fatal("a cancelled claim must stop the job")
	}
	if c.n != 1 {
		t.Fatalf("%d transactions begun, want 1 (none after the cancel)", c.n)
	}
}

// The same in the retry pass: with every row locked, the first retry chunk renews and cancels; no further chunk transaction begins.
func TestReconcileBeginsNoTransactionAfterCancelInTheRetryPass(t *testing.T) {
	q := newReqRig(t, "rc10", nil)
	r := q.req(t, "admin", q.c1, "a")
	for n := 1; n <= 3; n++ {
		q.link(t, r, n)
	}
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
	c := &countDB{DB: q.h}
	j := customers.DemandReconcileJob{DB: c, Batch: 1}
	var atRetry int
	rr := &runRec{cancel: cancel}
	j.BeforeRetry = func(pass int) {
		if pass == 0 {
			atRetry, rr.after = c.n, rr.progress+1 // the first retry chunk commits, renews the claim and the context is gone
		}
	}
	_ = j.Run(ctx, rr.run(q.ws, map[string]string{"trigger": "nightly"}))
	if atRetry == 0 || c.n != atRetry+1 {
		t.Fatalf("retry began at %d, total %d: want exactly one chunk transaction (none after the cancel)", atRetry, c.n)
	}
}

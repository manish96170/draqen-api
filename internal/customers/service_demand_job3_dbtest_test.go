//go:build dbtest

package customers_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

// F7 (revised by R2): a concurrent UNCOMMITTED insert of an issue_support row never blocks a page: the issue without a committed row is pending and the run ends
// with ErrDemandRetryLater after the bounded heal attempt (the platform lock timeout), reporting it through Pending.
func TestReconcileNeverWaitsOnAnUncommittedSupportInsert(t *testing.T) {
	q := newReqRig(t, "rj1", nil)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	q.owner(t, `INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) VALUES (':WS:', '`+r.String()+`', '`+q.issue(2).String()+`', '`+q.c1.String()+`');
DELETE FROM issue_support WHERE issue_id = '`+q.issue(2).String()+`'`)
	tx, err := q.ownerConn(t).Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(bg) }()
	if _, err = tx.Exec(bg, `INSERT INTO issue_support (workspace_id, issue_id, team_id) SELECT workspace_id, id, team_id FROM issues WHERE id = $1`, q.issue(2)); err != nil {
		t.Fatal(err)
	}
	var pending int
	j := q.job()
	j.Pending = func(n int) { pending = n }
	done := make(chan error, 1)
	go func() {
		done <- j.Run(deadline(t, q.rig), (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"}))
	}()
	if err = <-done; !isErr(err, customers.ErrDemandRetryLater) {
		t.Fatalf("the pages must not wait on an uncommitted insert, and the run must not succeed silently with a pending issue: %v", err)
	}
	if pending != 1 {
		t.Fatalf("pending %d, want 1", pending)
	}
	if q.demand(t, 1) != "1/1/1000" {
		t.Fatalf("the issue with a support row was not repaired: %s", q.demand(t, 1))
	}
}

// F9: the reconcile publishes the changed ids of each committed page through the DemandPublisher.
func TestReconcilePublishesChangedIssuesPerPage(t *testing.T) {
	q := newReqRig(t, "rj2", nil)
	q.link(t, q.req(t, "admin", q.c1, "a"), 1)
	q.link(t, q.req(t, "admin", q.c1, "b"), 2)
	q.owner(t, `UPDATE issue_support SET demand_request_count = 9`)
	pub := &pubFake{}
	j := q.job()
	j.Demand = pub
	if err := j.Run(q.ctx, (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"})); err != nil {
		t.Fatal(err)
	}
	seen := map[uuid.UUID]bool{}
	for _, p := range pub.got {
		for _, id := range p {
			seen[id] = true
		}
	}
	if !seen[q.issue(1)] || !seen[q.issue(2)] {
		t.Fatalf("published %v", pub.got)
	}
}

// F10 (revised by review round 2, R3): customer_demand.recomputed is staged once at the END of a completed run: a crash mid-run stages none, a retry with nothing left stages none
// (key demand:{job_id}); a retry with nothing left to repair stages none. The outbox key includes created_at, so more repairs on a retry would stage one more.
func TestReconcileStagesTheEventInThePageTransactionAndSurvivesACrash(t *testing.T) {
	q := newReqRig(t, "rj3", nil)
	q.link(t, q.req(t, "admin", q.c1, "a"), 1)
	q.owner(t, `UPDATE issue_support SET demand_request_count = 9`)
	job := uuid.New()
	run := (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"})
	run.ID = job
	j := q.job()
	j.AfterCommit = func(int) error { return errors.New("crash after the first page commit") }
	if err := j.Run(q.ctx, run); err == nil {
		t.Fatal("the crash must surface")
	}
	if q.events(t, "customer_demand.recomputed") != 0 {
		t.Fatal("a run cut short by a crash must stage no event (the event describes a COMPLETED run)")
	}
	if err := q.job().Run(q.ctx, run); err != nil {
		t.Fatal(err)
	}
	if n := q.events(t, "customer_demand.recomputed"); n != 0 {
		t.Fatalf("a retry with nothing left to repair staged %d events, want 0", n)
	}
}

// F14: the restricted counter and the written count reach Report only for pages that COMMITTED.
func TestReconcileReportsOnlyCommittedPages(t *testing.T) {
	q := newReqRig(t, "rj4", nil)
	q.link(t, q.req(t, "admin", q.c1, "a"), 1)
	q.owner(t, `UPDATE issue_support SET demand_request_count = 9`)
	q.hideIssue(t, 5)
	var written, restricted int
	j := q.job()
	j.Report = func(w, r int) { written, restricted = w, r }
	j.AfterApply = func() error { return errors.New("injected failure before the commit") }
	if err := j.Run(q.ctx, (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"})); err == nil {
		t.Fatal("the failure must surface")
	}
	if written != 0 || restricted != 0 {
		t.Fatalf("reported %d written, %d restricted from a rolled-back page", written, restricted)
	}
	if q.events(t, "customer_demand.recomputed") != 0 {
		t.Fatal("event from a rolled-back page")
	}
}

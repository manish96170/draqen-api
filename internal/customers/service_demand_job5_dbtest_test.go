//go:build dbtest

package customers_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

// R2: an issue with links and NO support row must not make the run succeed silently: the run first repairs it (the row is created in a small separate transaction
// after the page, ordered, nonblocking); an uncommitted competing insert makes it ErrDemandRetryLater, and once that insert rolled back the rerun repairs it.
func TestReconcilePendingIsNeverASilentSuccess(t *testing.T) {
	q := newReqRig(t, "rp1", nil)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	q.owner(t, `INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) VALUES (':WS:', '`+r.String()+`', '`+q.issue(2).String()+`', '`+q.c1.String()+`');
DELETE FROM issue_support WHERE issue_id = '`+q.issue(2).String()+`'`)
	tx, err := q.ownerConn(t).Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(bg, `INSERT INTO issue_support (workspace_id, issue_id, team_id) SELECT workspace_id, id, team_id FROM issues WHERE id = $1`, q.issue(2)); err != nil {
		t.Fatal(err)
	}
	err = q.job().Run(deadline(t, q.rig), (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"}))
	if !isErr(err, customers.ErrDemandRetryLater) {
		t.Fatalf("a pending issue must not be a silent success: %v", err)
	}
	_ = tx.Rollback(bg)
	if err = q.job().Run(deadline(t, q.rig), (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"})); err != nil {
		t.Fatalf("the rerun repairs it: %v", err)
	}
	if q.demand(t, 2) != "1/1/1000" {
		t.Fatalf("the missing row was not created and rolled up: %s", q.demand(t, 2))
	}
}

// R3: customer_demand.recomputed is staged ONCE at the end of a completed run with the run's totals across pages (and none when a run is cut short).
func TestReconcileEventCarriesTheRunTotalsAcrossPages(t *testing.T) {
	q := newReqRig(t, "rp2", nil)
	q.bulkIssues(t, 6)
	r := q.req(t, "admin", q.c1, "a")
	q.linkBulk(t, r, 6)
	q.owner(t, `INSERT INTO issue_support (workspace_id, issue_id, team_id) SELECT workspace_id, id, team_id FROM issues ON CONFLICT DO NOTHING`)
	j := q.job()
	j.Batch = 2
	run := (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"})
	if err := j.Run(q.ctx, run); err != nil {
		t.Fatal(err)
	}
	envs, _ := q.envelopes(t, "customer_demand.recomputed")
	if len(envs) != 1 {
		t.Fatalf("%d events", len(envs))
	}
	var n int
	_ = json.Unmarshal(envs[0].Payload["issues_changed"], &n)
	if n != 6 {
		t.Fatalf("issues_changed %d, want the run total 6", n)
	}
	// a run cut short by a crash after the first page stages no event
	q.owner(t, `DELETE FROM outbox WHERE type = 'customer_demand.recomputed'; UPDATE issue_support SET demand_request_count = 9`)
	j.AfterCommit = func(int) error { return errCrash }
	_ = j.Run(q.ctx, (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"}))
	if q.events(t, "customer_demand.recomputed") != 0 {
		t.Fatal("a run that did not complete staged the event")
	}
}

// R7: with a small batch the changed ids are published once per committed page.
func TestReconcilePublishesOncePerPageWithASmallBatch(t *testing.T) {
	q := newReqRig(t, "rp3", nil)
	q.bulkIssues(t, 4)
	r := q.req(t, "admin", q.c1, "a")
	q.linkBulk(t, r, 4)
	q.owner(t, `INSERT INTO issue_support (workspace_id, issue_id, team_id) SELECT workspace_id, id, team_id FROM issues ON CONFLICT DO NOTHING`)
	pub := &pubFake{}
	j := q.job()
	j.Batch, j.Demand = 2, pub
	if err := j.Run(q.ctx, (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"})); err != nil {
		t.Fatal(err)
	}
	seen := map[uuid.UUID]int{}
	for _, p := range pub.got {
		if len(p) > 2 {
			t.Fatalf("a publish of %d ids exceeds the batch of 2", len(p))
		}
		for _, id := range p {
			seen[id]++
		}
	}
	if len(pub.got) != 2 || len(seen) != 4 {
		t.Fatalf("%d publishes covering %d issues, want 2 pages of 2 (4 issues)", len(pub.got), len(seen))
	}
}

var errCrash = errors.New("crash after the first page commit")

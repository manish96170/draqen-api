//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

// P1-2: the partial-page retry matrix. Page [A,B] with B locked: A is repaired (event keyed by A); the retry sees [A,B] again with A unchanged and B repaired: both
// repairs persist, no error, and the two events carry DISTINCT keys.
func TestReconcileRetryOfAPartialPageKeepsBothRepairsAndDistinctEventKeys(t *testing.T) {
	q := newReqRig(t, "rq1", nil)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	q.link(t, r, 2)
	q.owner(t, `UPDATE issue_support SET demand_request_count = 9 WHERE issue_id IN ('`+q.issue(1).String()+`', '`+q.issue(2).String()+`')`)
	lo, hi := q.issue(1), q.issue(2)
	if lo.String() > hi.String() {
		lo, hi = hi, lo
	}
	tx, err := q.ownerConn(t).Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(bg) }()
	if _, err = tx.Exec(bg, `SELECT 1 FROM issue_support WHERE issue_id = $1 FOR UPDATE`, hi); err != nil { // B (the higher id) is locked
		t.Fatal(err)
	}
	job := uuid.New()
	run := (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"})
	run.ID = job
	j := q.job()
	j.BeforeRetry = func(pass int) {
		if pass == 0 {
			_ = tx.Rollback(bg) // B unlocks before the retry pass
		}
	}
	if err = j.Run(deadline(t, q.rig), run); err != nil {
		t.Fatalf("the retry of a partial page must succeed: %v", err)
	}
	q.same(t, "both repairs persist")
	if n := q.ownerInt(t, `SELECT count(DISTINCT idempotency_key) FROM outbox WHERE type = 'customer_demand.recomputed'`); n != 2 || q.events(t, "customer_demand.recomputed") != 2 {
		t.Fatalf("%d distinct keys for %d events, want 2 and 2", n, q.events(t, "customer_demand.recomputed"))
	}
}

// P2-3: customers_considered is the number of DISTINCT customers behind the repaired issues of the page (links of live requests), not 0 or 1 by trigger.
func TestReconcileEventCountsTheDistinctCustomersConsidered(t *testing.T) {
	q := newReqRig(t, "rq2", nil)
	q.link(t, q.req(t, "admin", q.c1, "a"), 1)
	q.link(t, q.req(t, "admin", q.c2, "b"), 1)
	q.link(t, q.req(t, "admin", q.c1, "c"), 2)
	q.owner(t, `UPDATE issue_support SET demand_request_count = 9`)
	if err := q.job().Run(q.ctx, (&runRec{}).run(q.ws, map[string]string{"trigger": "nightly"})); err != nil {
		t.Fatal(err)
	}
	envs, _ := q.envelopes(t, "customer_demand.recomputed")
	if len(envs) != 1 {
		t.Fatalf("%d events", len(envs))
	}
	var n int
	_ = json.Unmarshal(envs[0].Payload["customers_considered"], &n)
	if n != 2 {
		t.Fatalf("customers_considered %d, want 2 distinct customers", n)
	}
}

// P2-2: exactly 2000 raw rows that all end the list are NOT scope_too_complex; 2001 (one more raw row exists) is.
func TestListBoundaryOfTheScanLimit(t *testing.T) {
	for _, c := range []struct {
		n    int
		want string
	}{{2000, ""}, {2001, "scope_too_complex"}} {
		q := newReqRig(t, "rb"+itoaT(c.n), nil)
		q.bulkRequests(t, q.c2, "t", c.n)
		svc := q.scopedSvc(t, "scoped", q.c1)
		_, err := svc.ListRequests(q.ctx, q.actor("scoped"), customers.RequestListQuery{First: 5})
		if code(err) != c.want {
			t.Errorf("%d raw rows: got %v, want code %q", c.n, err, c.want)
		}
	}
}

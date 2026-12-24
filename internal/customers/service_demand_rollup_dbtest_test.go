//go:build dbtest

package customers_test

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

// Property: after random link, unlink, delete and restore operations (seeded, deterministic) the stored demand equals the brute-force recomputation.
func TestRollupEqualsBruteForceOverRandomLinkSets(t *testing.T) {
	q := newReqRig(t, "pr1", nil)
	c3 := q.insertRaw(t, "Gamma", "arr_cents=77;currency='EUR'")
	custs := []uuid.UUID{q.c1, q.c2, c3}
	rnd := rand.New(rand.NewSource(14))
	var reqs []uuid.UUID
	for i := range 6 {
		reqs = append(reqs, q.req(t, "admin", custs[i%3], fmt.Sprintf("r%d", i)))
	}
	deleted := map[uuid.UUID]bool{}
	for step := range 60 {
		r, n := reqs[rnd.Intn(len(reqs))], 1+rnd.Intn(5)
		var err error
		switch op := rnd.Intn(5); {
		case op < 2 && !deleted[r]:
			_, err = q.svc.LinkRequest(q.ctx, q.actor("admin"), r, q.issue(n).String())
		case op == 2 && !deleted[r]:
			_, err = q.svc.UnlinkRequest(q.ctx, q.actor("admin"), r, q.issue(n).String())
		case op == 3 && !deleted[r]:
			err, deleted[r] = q.svc.DeleteRequest(q.ctx, q.actor("admin"), r), true
		case op == 4 && deleted[r]:
			_, err = q.svc.RestoreRequest(q.ctx, q.actor("admin"), r)
			deleted[r] = false
		}
		if err != nil {
			t.Fatalf("step %d: %v", step, err)
		}
		if step%10 == 9 {
			q.same(t, fmt.Sprintf("step %d", step))
		}
	}
	q.same(t, "end")
}

// A NULL arr_base counts 0 (a currency without a rate); the FX notice is raised for a missing RATE only, never for an overflow (a NULL base with a rate in the table).
func TestMissingRateRaisesTheNoticeButOverflowDoesNot(t *testing.T) {
	n := &memNotifier{}
	m := &memFX{}
	q := newReqRig(t, "fx1", func(o *customers.Options) { o.FX, o.Notifier = m, n })
	eur := q.insertRaw(t, "Euro", "arr_cents=500;currency='EUR'")
	jpy := q.insertRaw(t, "Yen", "arr_cents=900;currency='JPY'")
	m.st = customers.FXStored{Found: true, Version: 1, Table: customers.Table{Base: "USD", Rates: map[string]customers.Rate{"JPY": mustRate(t, "150")}}}
	re, rj := q.req(t, "admin", eur, "e"), q.req(t, "admin", jpy, "j")
	q.link(t, re, 1)
	if len(n.keys) != 1 || n.cur[0][0] != "EUR" {
		t.Fatalf("missing rate: notices %v %v", n.keys, n.cur)
	}
	q.link(t, rj, 2)
	if len(n.keys) != 1 {
		t.Fatalf("an overflow (rate present, base NULL) must not raise the notice: %v", n.cur)
	}
	if q.demand(t, 1) != "1/1/0" || q.demand(t, 2) != "1/1/0" {
		t.Fatalf("NULL base counts 0: %s %s", q.demand(t, 1), q.demand(t, 2))
	}
}

func mustRate(t *testing.T, s string) customers.Rate {
	t.Helper()
	r, ok := customers.ParseRate(s)
	if !ok {
		t.Fatal(s)
	}
	return r
}

// sum(bigint) overflow fails the transaction (no wrap): nothing is written and the link is rolled back.
func TestRevenueSumOverflowFailsTheTransaction(t *testing.T) {
	q := newReqRig(t, "ov1", nil)
	big1 := q.insertRaw(t, "Big1", "arr_cents=1;currency='USD';arr_base_cents=9223372036854775000")
	big2 := q.insertRaw(t, "Big2", "arr_cents=1;currency='USD';arr_base_cents=9223372036854775000")
	r1, r2 := q.req(t, "admin", big1, "a"), q.req(t, "admin", big2, "b")
	q.link(t, r1, 1)
	if _, err := q.svc.LinkRequest(q.ctx, q.actor("admin"), r2, q.issue(1).String()); err == nil {
		t.Fatal("the overflow must fail")
	}
	if q.demand(t, 1) != "1/1/9223372036854775000" || q.ownerInt(t, `SELECT count(*) FROM customer_request_issues WHERE request_id = $1`, r2) != 0 {
		t.Fatalf("state after the failed link: %s", q.demand(t, 1))
	}
}

// Two requests of ONE customer on one issue are two requests and ONE customer, and the revenue counts that customer once.
func TestDistinctCustomersAreCountedOnce(t *testing.T) {
	q := newReqRig(t, "dc1", nil)
	q.link(t, q.req(t, "admin", q.c1, "a"), 1)
	q.link(t, q.req(t, "admin", q.c1, "b"), 1)
	if got := q.demand(t, 1); got != "2/1/1000" {
		t.Fatalf("demand %s, want 2/1/1000", got)
	}
}

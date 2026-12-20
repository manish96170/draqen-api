//go:build dbtest

package customers_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

// Acceptance: list p95 < 150 ms at 10k rows. 50 list calls (first page of 50 and a deep page by cursor, over every sort) through the REAL service,
// authorizer and composer on 10,000 customers; the 95th percentile (monotonic clock, after a warm-up) must be under the 150 ms acceptance itself and the numbers
// are logged (about 5 ms locally). The 50 calls cover the 6 sorts in both directions.
func TestListP95At10kRows(t *testing.T) {
	r := newRig(t, "p95", people)
	r.seedList(t, 10000)
	r.owner(t, `ANALYZE customers`)
	a := r.actor("admin")
	sorts := []string{"name", "arr_base_cents", "last_activity_at", "open_issue_count", "health_score", "created_at"}
	for _, by := range []string{"name", "arr_base_cents", "last_activity_at", "open_issue_count", "health_score", "created_at"} { // warm-up: plans, pools, caches
		if _, err := r.svc.List(r.ctx, a, customers.ListQuery{First: 50, OrderBy: by}); err != nil {
			t.Fatal(err)
		}
	}
	var took []time.Duration
	for i := 0; i < 50; i++ {
		q := customers.ListQuery{First: 50, OrderBy: sorts[i%len(sorts)], OrderDir: []string{"asc", "desc"}[(i/len(sorts))%2]}
		if i%2 == 1 {
			p, err := r.svc.List(r.ctx, a, customers.ListQuery{First: 250, OrderBy: q.OrderBy, OrderDir: q.OrderDir})
			if err != nil || p.PageInfo.EndCursor == nil {
				t.Fatal(err)
			}
			q.After = *p.PageInfo.EndCursor
		}
		start := time.Now()
		p, err := r.svc.List(r.ctx, a, q)
		took = append(took, time.Since(start))
		if err != nil || len(p.Nodes) != 50 {
			t.Fatalf("%+v: %v (%d rows)", q, err, len(p.Nodes))
		}
	}
	slices.Sort(took)
	p95 := took[len(took)*95/100]
	t.Logf("list over 10k rows, 50 calls: p50 %v, p95 %v, max %v (acceptance 150 ms, asserted)", took[len(took)/2], p95, took[len(took)-1])
	if p95 > 150*time.Millisecond {
		t.Fatalf("p95 %v", p95)
	}
}

// F14 11.5: any sort, three filters (status + tier + owner), a cursor about row 5000 of the 10,000: p95 over 50 calls through the real service.
func TestFilteredDeepListP95At10kRows(t *testing.T) {
	r := newRig(t, "p95f", people)
	r.seedList(t, 10000)
	owner, t1 := r.user("sales"), r.tier(1)
	r.owner(t, `UPDATE customers SET tier_id = '`+t1.String()+`', owner_id = '`+owner.String()+`'; ANALYZE customers`)
	a := r.actor("admin")
	f := customers.Filter{Statuses: []string{customers.StatusActive, customers.StatusProspect}, TierIDs: []uuid.UUID{t1}, OwnerIDs: []uuid.UUID{owner}}
	for _, by := range []string{"name", "arr_base_cents", "last_activity_at", "open_issue_count", "health_score", "created_at"} { // warm-up: plans, pools, caches
		if _, err := r.svc.List(r.ctx, a, customers.ListQuery{First: 50, OrderBy: by}); err != nil {
			t.Fatal(err)
		}
	}
	var took []time.Duration
	for i := 0; i < 50; i++ {
		q := customers.ListQuery{First: 50, OrderBy: []string{"name", "arr_base_cents", "last_activity_at", "open_issue_count", "health_score", "created_at"}[i%6], Filter: f}
		q.OrderDir = []string{"asc", "desc"}[(i/6)%2]
		deep := q
		deep.First = 250
		for hop := 0; hop < 20; hop++ {
			p, err := r.svc.List(r.ctx, a, deep)
			if err != nil || p.PageInfo.EndCursor == nil {
				t.Fatalf("%+v: %v", q, err)
			}
			if !p.PageInfo.HasNextPage {
				break
			}
			deep.After = *p.PageInfo.EndCursor
		}
		q.After = deep.After
		start := time.Now()
		if _, err := r.svc.List(r.ctx, a, q); err != nil {
			t.Fatalf("%+v: %v", q, err)
		}
		took = append(took, time.Since(start))
	}
	slices.Sort(took)
	p95 := took[len(took)*95/100]
	t.Logf("filtered deep list over 10k rows, 50 calls: p50 %v, p95 %v, max %v (budget 150 ms, asserted)", took[len(took)/2], p95, took[len(took)-1])
	if p95 > 150*time.Millisecond {
		t.Fatalf("p95 %v", p95)
	}
}

//go:build dbtest

package customers_test

import (
	"slices"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/customers"
)

// Acceptance: list p95 < 150 ms at 10k rows. 50 list calls (first page of 50 and a deep page by cursor, over every sort) through the REAL service,
// authorizer and composer on 10,000 customers; the 95th percentile must be under 3 x 150 ms (the margin keeps a busy CI host from flaking) and the numbers
// are logged. The plan shape (TestListUsesTheNamedIndexOfEachSort) is the strict check.
func TestListP95At10kRows(t *testing.T) {
	r := newRig(t, "p95", people)
	r.seedList(t, 10000)
	r.owner(t, `ANALYZE customers`)
	a := r.actor("admin")
	sorts := []string{"name", "arr_base_cents", "last_activity_at", "open_issue_count", "health_score", "created_at"}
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
	t.Logf("list over 10k rows, 50 calls: p50 %v, p95 %v, max %v (acceptance 150 ms, asserted at 450 ms)", took[len(took)/2], p95, took[len(took)-1])
	if p95 > 450*time.Millisecond {
		t.Fatalf("p95 %v", p95)
	}
}

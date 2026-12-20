//go:build dbtest

package customers_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const perfSamples = 30

var perfSorts = []string{"name", "arr_base_cents", "last_activity_at", "open_issue_count", "health_score", "created_at"}

// Acceptance (F14 11.5): `GET /v1/customers?first=50`, any sort, 3 filters, p95 < 150 ms at 10k rows. For EVERY combination of the 6 sorts, both directions
// and {no filter, status + tier + owner}, after a warm-up (not counted) perfSamples calls of a page of 50 from a cursor about a third of the way in are
// timed with a monotonic clock through the real service, authorizer and composer, and the p95 OF THAT COMBINATION must be under 150 ms (about 5 ms locally).
func TestListP95PerSortDirectionAndFilter(t *testing.T) {
	r := newRig(t, "p95", people)
	r.seedList(t, 10000)
	owner, t1 := r.user("sales"), r.tier(1)
	r.owner(t, `UPDATE customers SET tier_id = '`+t1.String()+`' WHERE substr(name, 6)::int % 4 = 0;
UPDATE customers SET owner_id = '`+owner.String()+`' WHERE substr(name, 6)::int % 6 IN (0, 1); ANALYZE customers`)
	a := r.actor("admin")
	three := customers.Filter{Statuses: []string{customers.StatusActive, customers.StatusProspect}, TierIDs: []uuid.UUID{t1}, OwnerIDs: []uuid.UUID{owner}}
	for _, f := range []struct {
		name string
		f    customers.Filter
	}{{"unfiltered", customers.Filter{}}, {"three filters", three}} {
		for _, by := range perfSorts {
			for _, dir := range []string{"asc", "desc"} {
				q := customers.ListQuery{First: 50, OrderBy: by, OrderDir: dir, Filter: f.f}
				q.After = r.cursorAt(t, a, q, 3)
				if _, err := r.svc.List(r.ctx, a, q); err != nil { // warm-up
					t.Fatal(err)
				}
				var took []time.Duration
				for i := 0; i < perfSamples; i++ {
					start := time.Now()
					if _, err := r.svc.List(r.ctx, a, q); err != nil {
						t.Fatal(err)
					}
					took = append(took, time.Since(start))
				}
				slices.Sort(took)
				p95 := took[len(took)*95/100]
				t.Logf("%s %s %s: p50 %v p95 %v max %v", f.name, by, dir, took[len(took)/2], p95, took[len(took)-1])
				if p95 > 150*time.Millisecond {
					t.Errorf("%s %s %s: p95 %v over the 150 ms acceptance", f.name, by, dir, p95)
				}
			}
		}
	}
}

// cursorAt walks pages of 250 and returns the cursor after `pages` of them (or the last one when the filtered set is shorter).
func (r *rig) cursorAt(t *testing.T, a reqctx.Actor, q customers.ListQuery, pages int) string {
	t.Helper()
	q.First = 250
	for i := 0; i < pages; i++ {
		p, err := r.svc.List(r.ctx, a, q)
		if err != nil {
			t.Fatal(err)
		}
		if p.PageInfo.EndCursor == nil || !p.PageInfo.HasNextPage {
			break
		}
		q.After = *p.PageInfo.EndCursor
	}
	return q.After
}

//go:build dbtest

package customers_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// seedList inserts n customers with a spread of every sort key, ties (equal keys, different ids) and nulls: health and activity are null for a third

// of the rows, arr is null for a fifth.

func (r *rig) seedList(t *testing.T, n int) {
	t.Helper()
	r.owner(t, fmt.Sprintf(`INSERT INTO customers (id, workspace_id, name, slug, status, health_score, health_band, last_activity_at, open_issue_count, arr_cents, currency, arr_base_cents, created_at)
SELECT md5(':WS:' || 'seed' || g)::uuid, ':WS:', 'Cust ' || lpad(g::text, 6, '0'), 'cust-' || g, (ARRAY['active','prospect','churned'])[1 + g %% 3],
  CASE WHEN g %% 3 = 0 THEN NULL ELSE (g %% 7) * 10 END, CASE WHEN g %% 3 = 0 THEN NULL ELSE (ARRAY['good','watch','at_risk'])[1 + g %% 3] END,
  CASE WHEN g %% 3 = 0 THEN NULL ELSE timestamptz '2026-01-01' + ((g %% 11) || ' days')::interval END, g %% 5,
  CASE WHEN g %% 5 = 0 THEN NULL ELSE g * 100 END, CASE WHEN g %% 5 = 0 THEN NULL ELSE 'USD' END, CASE WHEN g %% 5 = 0 THEN NULL ELSE (g %% 9) * 100 END,
  timestamptz '2026-02-01' + ((g %% 13) || ' hours')::interval
FROM generate_series(1, %d) g`, n))
}

// walk reads every page of a query and returns the slugs in order.

func (r *rig) walk(t *testing.T, tag string, q customers.ListQuery) []string {
	t.Helper()
	var out []string
	for i := 0; i < 1000; i++ {
		p, err := r.svc.List(r.ctx, r.actor(tag), q)
		if err != nil {
			t.Fatalf("%+v page %d: %v", q, i, err)
		}
		for _, v := range p.Nodes {
			out = append(out, v.Slug())
		}
		if !p.PageInfo.HasNextPage {
			return out
		}
		q.After = *p.PageInfo.EndCursor
	}
	t.Fatal("endless pagination")
	return nil
}

// Acceptance: keyset pagination on the 6 sorts, both directions, with the id as tie-break. Walking in pages of 7 must return exactly the rows of one

// big page in the same order, with no row twice and none missing, nulls last in both directions.

func TestKeysetOnTheSixSorts(t *testing.T) {
	r := newRig(t, "sorts", people)
	r.seedList(t, 90)
	for _, by := range []string{"name", "arr_base_cents", "last_activity_at", "open_issue_count", "health_score", "created_at"} {
		for _, dir := range []string{"asc", "desc"} {
			q := customers.ListQuery{OrderBy: by, OrderDir: dir}
			big := q
			big.First = 250
			want := r.walk(t, "admin", big)
			q.First = 7
			got := r.walk(t, "admin", q)
			if len(want) != 90 || !slices.Equal(got, want) {
				t.Errorf("%s %s: paged walk differs from the single page (%d vs %d rows)\n got %v\nwant %v", by, dir, len(got), len(want), got, want)
			}
			seen := map[string]bool{}
			for _, s := range got {
				if seen[s] {
					t.Errorf("%s %s: %s twice", by, dir, s)
				}
				seen[s] = true
			}
		}
	}
}

func TestSortOrderIsCorrectWithNullsLast(t *testing.T) {
	r := newRig(t, "nullslast", people)
	r.owner(t, `INSERT INTO customers (id, workspace_id, name, slug, health_score, health_band) VALUES
(md5('1')::uuid, ':WS:', 'A', 'a', 10, 'good'), (md5('2')::uuid, ':WS:', 'B', 'b', NULL, NULL), (md5('3')::uuid, ':WS:', 'C', 'c', 30, 'watch'), (md5('4')::uuid, ':WS:', 'D', 'd', NULL, NULL)`)
	asc := r.walk(t, "admin", customers.ListQuery{OrderBy: "health_score", OrderDir: "asc"})
	desc := r.walk(t, "admin", customers.ListQuery{OrderBy: "health_score", OrderDir: "desc"})
	if !slices.Equal(asc[:2], []string{"a", "c"}) || !slices.Equal(desc[:2], []string{"c", "a"}) {
		t.Fatalf("asc %v desc %v", asc, desc)
	}
	if !slices.Contains(asc[2:], "b") || !slices.Contains(desc[2:], "d") {
		t.Fatalf("nulls must come last in both directions: %v %v", asc, desc)
	}
}

func TestDefaultOrderIsNameAscending(t *testing.T) {
	r := newRig(t, "defsort", people)
	for _, n := range []string{"banana", "Apple", "cherry"} {
		r.create(t, "admin", customers.CreateInput{Name: n})
	}
	p, err := r.svc.List(r.ctx, r.actor("admin"), customers.ListQuery{})
	if err != nil || len(p.Nodes) != 3 || p.Nodes[0].Name() != "Apple" || p.Nodes[2].Name() != "cherry" {
		t.Fatalf("%v %+v", err, p.Nodes)
	}
	if p.TotalCount != nil {
		t.Fatal("total_count only with count=true")
	}
	p, _ = r.svc.List(r.ctx, r.actor("admin"), customers.ListQuery{Count: true, First: 1})
	if p.TotalCount == nil || *p.TotalCount != 3 || len(p.Nodes) != 1 || !p.PageInfo.HasNextPage || p.PageInfo.EndCursor == nil {
		t.Fatalf("count page: %+v", p)
	}
}

// RULE-3: ordering by arr_base_cents needs customer.financial.read: 403, not a silent ordering whose sequence would reveal the ARR. The list rows of

// an actor without the atom have no financial key in the serialized JSON.

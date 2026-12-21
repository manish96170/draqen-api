//go:build dbtest

package customers_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestListFiltersAndExclusions(t *testing.T) {
	r := newRig(t, "filters", people)
	owner := r.user("sales")
	r.seedList(t, 30)
	r.owner(t, `UPDATE customers SET owner_id = '`+owner.String()+`' WHERE slug IN ('cust-1','cust-2')`)
	t1 := r.tier(1)
	r.owner(t, `UPDATE customers SET tier_id = '`+t1.String()+`' WHERE slug IN ('cust-2','cust-3')`)
	arch := r.insertRaw(t, "Archived One", "archived_at=now()")
	_ = arch
	r.insertRaw(t, "Deleted One", "deleted_at=now()")
	r.insertRaw(t, "Merged One", "merged_into_customer_id=(SELECT id FROM customers WHERE slug = 'cust-1')")
	all := r.walk(t, "admin", customers.ListQuery{First: 250})
	if len(all) != 30 {
		t.Fatalf("archived, deleted and merged rows are excluded by default: %d", len(all))
	}
	if withArch := r.walk(t, "admin", customers.ListQuery{First: 250, IncludeArchived: true}); len(withArch) != 31 || slices.Contains(withArch, "merged-one") || slices.Contains(withArch, "deleted-one") {
		t.Fatalf("include_archived: %d (merged and deleted stay out)", len(withArch))
	}
	cases := map[string]struct {
		f    customers.Filter
		want int
	}{
		"owner":   {customers.Filter{OwnerIDs: []uuid.UUID{owner}}, 2},
		"tier":    {customers.Filter{TierIDs: []uuid.UUID{t1}}, 2},
		"status":  {customers.Filter{Statuses: []string{customers.StatusProspect}}, 10},
		"band":    {customers.Filter{HealthBands: []string{"watch"}}, 10},
		"q":       {customers.Filter{Q: "cust 00002"}, 10},
		"q exact": {customers.Filter{Q: "CUST 000001"}, 1},
		"q wild":  {customers.Filter{Q: "%"}, 0},
	}
	for name, tc := range cases {
		if got := r.walk(t, "admin", customers.ListQuery{First: 250, Filter: tc.f}); len(got) != tc.want {
			t.Errorf("%s: %d rows, want %d: %v", name, len(got), tc.want, got)
		}
	}
	for name, f := range map[string]customers.Filter{"status": {Statuses: []string{"bogus"}}, "band": {HealthBands: []string{"x"}}} {
		if _, err := r.svc.List(r.ctx, r.actor("admin"), customers.ListQuery{Filter: f}); code(err) != "invalid" {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, q := range map[string]customers.ListQuery{"first": {First: 251}, "neg": {First: -1}, "order": {OrderBy: "arr_cents"}, "dir": {OrderDir: "up"}} {
		if _, err := r.svc.List(r.ctx, r.actor("admin"), q); code(err) != "invalid" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFinancialSortIsRefusedAndRowsAreStripped(t *testing.T) {
	r := newRig(t, "finsort", people)
	r.seedList(t, 12)
	for _, tag := range []string{"viewer", "sales"} {
		_, err := r.svc.List(r.ctx, r.actor(tag), customers.ListQuery{OrderBy: "arr_base_cents"})
		ae, ok := err.(*apperr.Error)
		if !ok || ae.Code != apperr.CodeForbidden || ae.Fields[0].Path != "order_by" || ae.Fields[0].Code != customers.CodeFinancialRead {
			t.Fatalf("%s: %v", tag, err)
		}
		p, err := r.svc.List(r.ctx, r.actor(tag), customers.ListQuery{First: 100, OrderBy: "health_score", OrderDir: "desc"})
		if err != nil || len(p.Nodes) != 12 {
			t.Fatalf("%s: %v", tag, err)
		}
		noFinancial(t, tag+" list", p)
		for _, n := range p.Nodes {
			noFinancial(t, tag+" row", n)
		}
	}
	p, err := r.svc.List(r.ctx, r.actor("finread"), customers.ListQuery{First: 100, OrderBy: "arr_base_cents", OrderDir: "desc"})
	if err != nil || len(p.Nodes) != 12 {
		t.Fatalf("financial reader: %v", err)
	}
	for _, k := range financialKeys {
		if _, ok := keys(t, p.Nodes[0])[k]; !ok {
			t.Errorf("financial row misses %q", k)
		}
	}
}

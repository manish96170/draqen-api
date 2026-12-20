//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// P2-5: create, edit and a financial edit write a `log` audit row with no value; a no-op patch writes none.
func TestWritesAreAudited(t *testing.T) {
	r := newRig(t, "audit", people)
	count := func(action string) int {
		return r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND action = $2 AND level = 'log'`, r.ws, action)
	}
	c := r.create(t, "admin", customers.CreateInput{Name: "Audited", ARRCents: ptr(int64(424242)), Currency: ptr("USD")})
	if count("customer.created") != 1 {
		t.Fatal("no audit row for create")
	}
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Status: ptr(customers.StatusChurned)}); err != nil || count("customer.updated") != 1 {
		t.Fatalf("edit: %v %d", err, count("customer.updated"))
	}
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), ARRCents: customers.Some(ptr(int64(535353)))}); err != nil ||
		count("customer.updated") != 2 || count("customer.contract_updated") != 1 {
		t.Fatalf("financial edit: %v", err)
	}
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Status: ptr(customers.StatusChurned)}); err != nil || count("customer.updated") != 2 {
		t.Fatalf("no-op patch must write no audit row: %v", err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND (metadata::text LIKE '%424242%' OR metadata::text LIKE '%535353%')`, r.ws); n != 0 {
		t.Fatalf("%d audit rows carry a financial value", n)
	}
}

// P2-6: count=true is bounded at 100000 with total_count_capped; below the cap it is exact.
func TestCountIsBounded(t *testing.T) {
	r := newRig(t, "count", people)
	r.seedList(t, 7)
	p, err := r.svc.List(r.ctx, r.actor("admin"), customers.ListQuery{First: 1, Count: true})
	if err != nil || *p.TotalCount != 7 || p.TotalCountCapped {
		t.Fatalf("exact: %v %+v", err, p)
	}
	r.owner(t, `INSERT INTO customers (id, workspace_id, name, slug) SELECT md5(':WS:' || 'big' || g)::uuid, ':WS:', 'Big ' || g, 'big-' || g FROM generate_series(1, 100002) g`)
	p, err = r.svc.List(r.ctx, r.actor("admin"), customers.ListQuery{First: 1, Count: true})
	if err != nil || *p.TotalCount != customers.CountCap || !p.TotalCountCapped {
		t.Fatalf("capped: %v %v %v", err, p.TotalCount, p.TotalCountCapped)
	}
	if k := keys(t, p); string(k["total_count_capped"]) != "true" {
		t.Fatalf("flag not serialized: %v", k)
	}
}

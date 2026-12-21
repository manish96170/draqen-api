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
	c := r.create(t, "admin", customers.CreateInput{Name: "Audited", ARRCents: ptr(int64(918273641)), Currency: ptr("USD")})
	if count("customer.created") != 1 {
		t.Fatal("no audit row for create")
	}
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Status: ptr(customers.StatusChurned)}); err != nil || count("customer.updated") != 1 {
		t.Fatalf("edit: %v %d", err, count("customer.updated"))
	}
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), ARRCents: customers.Some(ptr(int64(918273642)))}); err != nil ||
		count("customer.updated") != 2 || count("customer.contract_updated") != 1 {
		t.Fatalf("financial edit: %v", err)
	}
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Status: ptr(customers.StatusChurned)}); err != nil || count("customer.updated") != 2 {
		t.Fatalf("no-op patch must write no audit row: %v", err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND (metadata::text LIKE '%918273641%' OR metadata::text LIKE '%918273642%')`, r.ws); n != 0 {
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

// R3-3: no financial VALUE is stored where the app role can read it. A contract, ARR or currency change records the changed field names (audit reason),
// never a value, in audit_log and in audit_payloads; the event carries no value; an ordinary edit carries no reason; a no-op patch writes nothing.
func TestContractChangeAuditNamesFieldsAndStoresNoValue(t *testing.T) {
	r := newRig(t, "auditpay", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Payload", ARRCents: ptr(int64(918273641)), Currency: ptr("USD")})
	a := r.actor("admin")
	if _, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: c.Slug(), Status: ptr(customers.StatusChurned)}); err != nil {
		t.Fatal(err)
	}
	reason := func() int {
		return r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND action = 'customer.contract_updated' AND metadata->>'reason' = 'arr_cents'`, r.ws)
	}
	if reason() != 0 {
		t.Fatal("an ordinary edit wrote a contract audit row")
	}
	if _, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: c.Slug(), ARRCents: customers.Some(ptr(int64(918273642)))}); err != nil || reason() != 1 {
		t.Fatalf("contract edit: %v %d", err, reason())
	}
	for _, q := range []string{`SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND metadata::text ~ '(918273641|918273642)'`,
		`SELECT count(*) FROM audit_payloads WHERE workspace_id = $1 AND (coalesce(before::text, '') || coalesce(after::text, '')) ~ '(918273641|918273642)'`} {
		if n := r.ownerInt(t, q, r.ws); n != 0 {
			t.Fatalf("%d rows carry a financial value: %s", n, q)
		}
	}
	_, raws := r.envelopes(t, "customer.contract_updated")
	if len(raws) != 1 || contains(raws[0], "918273641") || contains(raws[0], "918273642") {
		t.Fatalf("the event payload must carry no value: %v", raws)
	}
	if _, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: c.Slug(), ARRCents: customers.Some(ptr(int64(918273642)))}); err != nil || reason() != 1 {
		t.Fatalf("no-op patch: %v %d", err, reason())
	}
	_, err := r.svc.Update(r.ctx, r.actor("sales"), customers.UpdateInput{Ref: c.Slug(), ARRCents: customers.Some(ptr(int64(918273646)))})
	if err == nil || contains(err.Error(), "918273646") || contains(err.Error(), "918273642") {
		t.Fatalf("the refusal must not carry a value: %v", err)
	}
}

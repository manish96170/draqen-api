//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// P2-2: contract putFxRates is customer.tier.manage only (customers.yaml x-permissions). The tier manager without customer.read saves the table, but the
// body of the response and the current of a stale 409 are the GET projection of HIS read decision: no rates, no as_of, no missing currencies.
func TestTierManagerWithoutReadSavesButSeesNoTable(t *testing.T) {
	r, _ := fxRig(t, "fxtierm")
	r.addARR(t, "Gbp", "GBP", 100)
	v, err := r.svc.PutFXRates(r.ctx, r.actor("tier"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.9")})
	if err != nil {
		t.Fatal(err)
	}
	m := keys(t, v)
	if string(m["rates"]) != "{}" || string(m["missing_currencies"]) != "[]" || m["as_of"] != nil || v.FXVersion == "" || v.ExpectedVersion != 1 {
		t.Fatalf("the body of a tier manager without read shows the table: %v", m)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'customer_fx_rates.updated'`, r.ws); n != 1 {
		t.Fatalf("%d events", n)
	}
	zero := 0
	_, err = r.svc.PutFXRates(r.ctx, r.actor("tier"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.8"), ExpectedVersion: &zero})
	ae, ok := err.(*apperr.Error)
	if !ok || ae.Status != 409 {
		t.Fatalf("%v", err)
	}
	cur, _ := json.Marshal(ae.Extensions["current"])
	var body struct {
		Rates map[string]json.Number `json:"rates"`
		AsOf  *string                `json:"as_of"`
	}
	_ = json.Unmarshal(cur, &body)
	if len(body.Rates) != 0 || body.AsOf != nil {
		t.Fatalf("the 409 current shows the table: %s", cur)
	}
	if _, err = r.svc.GetFXRates(r.ctx, r.actor("tier")); code(err) != string(apperr.CodeForbidden) {
		t.Fatalf("GET without customer.read: %v", err)
	}
}

// P1-4: A, B, A: three events, three keys; the content hash of A repeats in the payload only.
func TestFXABAStagesThreeEventsWithDistinctKeys(t *testing.T) {
	r, _ := fxRig(t, "fxaba")
	a := r.actor("admin")
	for _, rate := range []string{"0.9", "0.8", "0.9"} {
		if _, err := r.svc.PutFXRates(r.ctx, a, customers.FXInput{Base: "USD", Rates: nums("EUR", rate), AsOf: ptr("2026-12-01")}); err != nil {
			t.Fatal(err)
		}
	}
	evs, _ := r.envelopes(t, "customer_fx_rates.updated")
	if len(evs) != 3 {
		t.Fatalf("%d events", len(evs))
	}
	k1 := evs[0].IK
	k2 := evs[1].IK
	k3 := evs[2].IK
	if k1 == k2 || k2 == k3 || k1 == k3 {
		t.Fatalf("keys: %v %v %v", k1, k2, k3)
	}
	if string(evs[0].Payload["fx_version"]) != string(evs[2].Payload["fx_version"]) {
		t.Fatal("A and A have the same content hash")
	}
}

// P2-4: an unsaved table has no as_of key.
func TestUnsavedTableOmitsAsOf(t *testing.T) {
	r, _ := fxRig(t, "fxunsaved")
	v, _ := r.svc.GetFXRates(r.ctx, r.actor("viewer"))
	if _, ok := keys(t, v)["as_of"]; ok {
		t.Fatal("as_of is present on an unsaved table")
	}
}

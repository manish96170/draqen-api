//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestFXSameTableIsANoOpAndExpectedVersionGuards(t *testing.T) {
	r, _ := fxRig(t, "fxnoop")
	a := r.actor("admin")
	asOf := "2026-12-01"
	in := customers.FXInput{Base: "USD", Rates: nums("EUR", "0.9"), AsOf: &asOf}
	v1, err := r.svc.PutFXRates(r.ctx, a, in)
	if err != nil {
		t.Fatal(err)
	}
	in2 := in
	in2.Rates = nums("EUR", "0.90")
	v2, err := r.svc.PutFXRates(r.ctx, a, in2)
	if err != nil || v2.FXVersion != v1.FXVersion || v2.ExpectedVersion != 1 {
		t.Fatalf("%v %+v", err, v2)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'customer_fx_rates.updated'`, r.ws); n != 1 {
		t.Fatalf("%d events for an unchanged table", n)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.arr_rebase' AND idempotency_key NOT LIKE '%:c:%'`, r.ws); n != 1 {
		t.Fatalf("%d jobs for an unchanged table", n)
	}
	stale := 0
	in3 := customers.FXInput{Base: "USD", Rates: nums("EUR", "0.8"), AsOf: &asOf, ExpectedVersion: &stale}
	_, err = r.svc.PutFXRates(r.ctx, a, in3)
	ae, ok := err.(*apperr.Error)
	if !ok || ae.Status != 409 {
		t.Fatalf("%v", err)
	}
	cur, _ := json.Marshal(ae.Extensions["current"])
	if len(keys(t, json.RawMessage(cur))) != 7 {
		t.Fatalf("the 409 current is not the FxRates body: %s", cur)
	}
	one := 1
	in3.ExpectedVersion = &one
	if v, err := r.svc.PutFXRates(r.ctx, a, in3); err != nil || v.ExpectedVersion != 2 {
		t.Fatalf("%v %+v", err, v)
	}
}

func TestFXStaleIsComputedOnRead(t *testing.T) {
	r, _ := fxRig(t, "fxstale")
	old := time.Now().UTC().AddDate(0, 0, -91).Format("2006-01-02")
	if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.9"), AsOf: &old}); err != nil {
		t.Fatal(err)
	}
	if v, _ := r.svc.GetFXRates(r.ctx, r.actor("viewer")); !v.Stale {
		t.Fatal("91 days old is stale")
	}
}

// RULE-3 with the table: a customer written after the table was stored gets its arr_base and fx_version in the same statement.
func TestFXCreateAndPatchConvertWithTheStoredTable(t *testing.T) {
	r, _ := fxRig(t, "fxcreate")
	if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.9", "JPY", "150")}); err != nil {
		t.Fatal(err)
	}
	ver, _ := r.svc.GetFXRates(r.ctx, r.actor("admin"))
	r.addARR(t, "EurCo", "EUR", 9000)
	r.addARR(t, "GbpCo", "GBP", 100)
	if c, v := r.arrBase(t, "EurCo"); c == nil || *c != 10000 || v == nil || *v != ver.FXVersion {
		t.Fatalf("eur %v %v", c, v)
	}
	if c, v := r.arrBase(t, "GbpCo"); c != nil || v == nil || *v != ver.FXVersion {
		t.Fatalf("gbp %v %v", c, v)
	}
	cur := "JPY"
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: "gbpco", Currency: customers.Some(&cur), ARRCents: customers.Some(ptr(int64(30000)))}); err != nil {
		t.Fatal(err)
	}
	if c, _ := r.arrBase(t, "GbpCo"); c == nil || *c != 20000 {
		t.Fatalf("jpy %v", c)
	}
}

func TestFXWithoutThePortFailsClosed(t *testing.T) {
	r := newRig(t, "fxnoport", u05)
	if _, err := r.svc.GetFXRates(r.ctx, r.actor("admin")); err != customers.ErrNoFXSettings {
		t.Fatal(err)
	}
	if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "1")}); err != customers.ErrNoFXSettings {
		t.Fatal(err)
	}
}

func TestFXMissingCurrenciesIgnoreDeletedAndMergedCustomers(t *testing.T) {
	r, _ := fxRig(t, "fxmiss")
	r.addARR(t, "GbpCo", "GBP", 100)
	r.addARR(t, "ChfCo", "CHF", 100)
	r.owner(t, `UPDATE customers SET deleted_at = now() WHERE name = 'ChfCo'`)
	v, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.9")})
	if err != nil || len(v.MissingCurrencies) != 1 || v.MissingCurrencies[0] != "GBP" {
		t.Fatalf("%v %+v", err, v)
	}
}

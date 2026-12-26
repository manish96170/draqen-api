//go:build dbtest

package customers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestFXPutPermissionsAndReadRule(t *testing.T) {
	r, _ := fxRig(t, "fxperm")
	in := customers.FXInput{Base: "USD", Rates: nums("EUR", "0.9")}
	for _, tag := range []string{"viewer", "editor", "nogrant"} {
		if _, err := r.svc.PutFXRates(r.ctx, r.actor(tag), in); code(err) != string(apperr.CodeForbidden) {
			t.Errorf("%s put: %v", tag, err)
		}
	}
	if _, err := r.svc.PutFXRates(r.ctx, r.actor("custmem"), in); code(err) != string(apperr.CodeForbidden) {
		t.Errorf("customer member put: %v", err)
	}
	for _, tag := range []string{"nogrant", "tier"} {
		if _, err := r.svc.GetFXRates(r.ctx, r.actor(tag)); code(err) != string(apperr.CodeForbidden) {
			t.Errorf("%s get: %v", tag, err)
		}
	}
	if _, err := r.svc.GetFXRates(r.ctx, r.actor("viewer")); err != nil {
		t.Errorf("viewer get: %v", err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'customer_fx_rates.updated'`, r.ws); n != 0 {
		t.Fatalf("a refused put staged %d events", n)
	}
}

func TestFXGetSerializedKeysAreTheContractKeys(t *testing.T) {
	r, _ := fxRig(t, "fxkeys")
	v, err := r.svc.GetFXRates(r.ctx, r.actor("viewer"))
	if err != nil {
		t.Fatal(err)
	}
	m := keys(t, v)
	for _, k := range []string{"base", "rates", "fx_version", "stale", "expected_version"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %q", k)
		}
	}
	// M2: a reader without an unrestricted financial plan gets no missing_currencies; the admin (both plans unrestricted) gets the derived list.
	if len(m) != 5 || string(m["rates"]) != "{}" || string(m["base"]) != `"USD"` {
		t.Fatalf("%v", m)
	}
	av, err := r.svc.GetFXRates(r.ctx, r.actor("admin"))
	if err != nil || string(keys(t, av)["missing_currencies"]) != "[]" {
		t.Fatalf("admin: %v %v", err, keys(t, av))
	}
	r.addARR(t, "GbpCo", "GBP", 100)
	if av, _ = r.svc.GetFXRates(r.ctx, r.actor("admin")); string(keys(t, av)["missing_currencies"]) != `["GBP"]` {
		t.Fatalf("admin: %v", keys(t, av))
	}
	if v, _ = r.svc.GetFXRates(r.ctx, r.actor("viewer")); keys(t, v)["missing_currencies"] != nil {
		t.Fatalf("viewer sees missing_currencies: %v", keys(t, v))
	}
	r.addARR(t, "EurCo", "EUR", 9200)
	if _, err = r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.920", "JPY", "150.50")}); err != nil {
		t.Fatal(err)
	}
	v, _ = r.svc.GetFXRates(r.ctx, r.actor("viewer"))
	if got := string(keys(t, v)["rates"]); got != `{"EUR":0.92,"JPY":150.5}` {
		t.Fatalf("rates %s", got)
	}
}

func TestFXPutValidationIs422AndStagesNothing(t *testing.T) {
	r, m := fxRig(t, "fxval")
	a := r.actor("admin")
	for name, in := range map[string]customers.FXInput{
		"unknown":   {Base: "USD", Rates: nums("QQQ", "1")},
		"base":      {Base: "USD", Rates: nums("USD", "1")},
		"zero":      {Base: "USD", Rates: nums("EUR", "0")},
		"decimals":  {Base: "USD", Rates: nums("EUR", "0.123456789")},
		"bad base":  {Base: "QQQ", Rates: nums("EUR", "1")},
		"bad as_of": {Base: "USD", Rates: nums("EUR", "1"), AsOf: ptr("yesterday")},
	} {
		_, err := r.svc.PutFXRates(r.ctx, a, in)
		if ae, ok := err.(*apperr.Error); !ok || ae.Status != 422 {
			t.Errorf("%s: %v", name, err)
		}
	}
	if m.st.Found {
		t.Fatal("a refused put saved")
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.arr_rebase' AND idempotency_key NOT LIKE '%:c:%'`, r.ws); n != 0 {
		t.Fatalf("%d jobs", n)
	}
}

func TestFXBaseChangeNeedsConfirmRebase(t *testing.T) {
	r, m := fxRig(t, "fxbase")
	a := r.actor("admin")
	if _, err := r.svc.PutFXRates(r.ctx, a, customers.FXInput{Base: "USD", Rates: nums("EUR", "0.9")}); err != nil {
		t.Fatal(err)
	}
	_, err := r.svc.PutFXRates(r.ctx, a, customers.FXInput{Base: "EUR", Rates: nums("USD", "1.1")})
	if ae, ok := err.(*apperr.Error); !ok || ae.Status != 422 || code(err) != customers.CodeRebaseConfirm {
		t.Fatalf("%v", err)
	}
	if m.st.Table.Base != "USD" || m.st.Version != 1 {
		t.Fatalf("saved without confirmation: %+v", m.st)
	}
	v, err := r.svc.PutFXRates(r.ctx, a, customers.FXInput{Base: "EUR", Rates: nums("USD", "1.1"), ConfirmRebase: true})
	if err != nil || v.Base != "EUR" {
		t.Fatalf("%v %+v", err, v)
	}
	evs, raws := r.envelopes(t, "customer_fx_rates.updated")
	if len(evs) != 2 {
		t.Fatalf("%d events", len(evs))
	}
	var env struct {
		From map[string]string `json:"updated_from"`
	}
	if err = json.Unmarshal([]byte(raws[1]), &env); err != nil || env.From["base"] != "USD" || env.From["fx_version"] == "" {
		t.Fatalf("the base change event lacks the previous base: %s", raws[1])
	}
}

func TestFXEventCarriesNoRateValuesAndAuditNamesOnly(t *testing.T) {
	r, _ := fxRig(t, "fxev")
	r.addARR(t, "GbpCo", "GBP", 5000)
	if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.918273645", "JPY", "151.3456")}); err == nil {
		t.Fatal("9 decimals accepted")
	}
	if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.91827364", "JPY", "151.3456")}); err != nil {
		t.Fatal(err)
	}
	evs, raws := r.envelopes(t, "customer_fx_rates.updated")
	if len(evs) != 1 || evs[0].Visibility != "internal" || !evs[0].Audience.Internal {
		t.Fatalf("%+v", evs)
	}
	for _, secret := range []string{"0.91827364", "151.3456"} {
		if strings.Contains(raws[0], secret) {
			t.Errorf("the event carries a rate value %s", secret)
		}
		if n := r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND metadata::text LIKE '%'||$2||'%'`, r.ws, secret); n != 0 {
			t.Errorf("an audit row carries %s", secret)
		}
	}
	for _, k := range []string{"base", "as_of", "currency_count", "fx_version", "missing_for_customers"} {
		if _, ok := evs[0].Payload[k]; !ok {
			t.Errorf("payload lacks %s", k)
		}
	}
	if string(evs[0].Payload["missing_for_customers"]) != "1" || string(evs[0].Payload["currency_count"]) != "2" {
		t.Fatalf("%v", evs[0].Payload)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND action = 'customer_fx_rates.updated' AND level = 'log'`, r.ws); n != 1 {
		t.Fatalf("%d audit rows", n)
	}
}

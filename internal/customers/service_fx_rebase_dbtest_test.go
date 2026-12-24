//go:build dbtest

package customers_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func TestFXPutRebaseEndToEnd(t *testing.T) {
	r, m := fxRig(t, "fxe2e")
	n := &memNotifier{}
	r.addARR(t, "UsdCo", "USD", 12345)
	r.addARR(t, "EurCo", "EUR", 9200)
	r.addARR(t, "JpyCo", "JPY", 15000)
	r.addARR(t, "GbpCo", "GBP", 5000) // no rate
	asOf := time.Now().UTC().Format("2006-01-02")
	v, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.92", "JPY", "150"), AsOf: &asOf})
	if err != nil {
		t.Fatal(err)
	}
	if v.FXVersion == "" || len(v.FXVersion) != 12 || v.Stale || len(v.MissingCurrencies) != 1 || v.MissingCurrencies[0] != "GBP" || v.ExpectedVersion != 1 {
		t.Fatalf("%+v", v)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.arr_rebase' AND idempotency_key NOT LIKE '%:c:%'`, r.ws); n != 1 {
		t.Fatalf("%d rebase jobs queued", n)
	}
	if err = r.rebaseJob(t, m, n, 2).Run(bg, jobs.Run{Workspace: r.ws}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int64{"UsdCo": 12345, "EurCo": 10000, "JpyCo": 10000} {
		c, ver := r.arrBase(t, name)
		if c == nil || *c != want || ver == nil || *ver != v.FXVersion {
			t.Errorf("%s: %v %v, want %d at %s", name, c, ver, want, v.FXVersion)
		}
	}
	if c, ver := r.arrBase(t, "GbpCo"); c != nil || ver == nil || *ver != v.FXVersion {
		t.Errorf("no rate: base %v version %v", c, ver)
	}
	if len(n.keys) != 1 || len(n.cur[0]) != 1 || n.cur[0][0] != "GBP" {
		t.Fatalf("notice %v %v", n.keys, n.cur)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.demand_reconcile'`, r.ws); n != 1 {
		t.Fatalf("%d demand_reconcile queued", n)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.health_recompute'`, r.ws); n != 0 {
		t.Fatalf("health is off but %d health_recompute queued", n)
	}
}

func TestFXRebaseIsIdempotentOnTheDatabase(t *testing.T) {
	r, m := fxRig(t, "fxidem")
	n := &memNotifier{}
	for i, cur := range []string{"USD", "EUR", "JPY", "EUR", "USD", "JPY", "KWD"} {
		r.addARR(t, "C"+string(rune('A'+i)), cur, int64(1000+i))
	}
	if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.9", "JPY", "150", "KWD", "0.3")}); err != nil {
		t.Fatal(err)
	}
	j := r.rebaseJob(t, m, n, 3)
	if err := j.Run(bg, jobs.Run{Workspace: r.ws}); err != nil {
		t.Fatal(err)
	}
	snap := func() string {
		return r.ownerStr(t, `SELECT string_agg(name || ':' || coalesce(arr_base_cents::text, 'null') || ':' || coalesce(arr_base_fx_version, '-') || ':' || version || ':' || updated_at::text, ',' ORDER BY name) FROM customers WHERE workspace_id = $1`, r.ws)
	}
	first := snap()
	if err := j.Run(bg, jobs.Run{Workspace: r.ws}); err != nil {
		t.Fatal(err)
	}
	if second := snap(); second != first {
		t.Fatalf("a second run changed rows:\n%s\n%s", first, second)
	}
	if strings.Contains(first, ":null:") {
		t.Fatalf("every currency has a rate: %s", first)
	}
}

func TestFXRebaseDoesNotBumpVersionOrEmitCustomerEvents(t *testing.T) {
	r, m := fxRig(t, "fxquiet")
	r.addARR(t, "EurCo", "EUR", 9200)
	before := r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type LIKE 'customer.%'`, r.ws)
	if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.92")}); err != nil {
		t.Fatal(err)
	}
	if err := r.rebaseJob(t, m, &memNotifier{}, 0).Run(bg, jobs.Run{Workspace: r.ws}); err != nil {
		t.Fatal(err)
	}
	if v := r.ownerInt(t, `SELECT version FROM customers WHERE workspace_id = $1 AND name = 'EurCo'`, r.ws); v != 1 {
		t.Fatalf("version %d", v)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type LIKE 'customer.%'`, r.ws); n != before { // the rebase emits none (customer_fx_rates.updated is not customer.*)
		t.Fatalf("outbox customer.* rows %d, was %d", n, before)
	}
}

func nums2(m map[string]string) map[string]json.Number {
	out := map[string]json.Number{}
	for k, v := range m {
		out[k] = json.Number(v)
	}
	return out
}

func bgNow() time.Time { return time.Now().UTC() }

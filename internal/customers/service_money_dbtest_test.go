//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// RULE-3: arr_cents and currency are both set or both null, the currency is a known ISO 4217 code, the contract period is ordered.
func TestCreateARRCurrencyPairAndPeriod(t *testing.T) {
	r := newRig(t, "money", people)
	a := r.actor("admin")
	for name, in := range map[string]customers.CreateInput{
		"arr without currency": {Name: "A", ARRCents: ptr(int64(100))},
		"currency without arr": {Name: "B", Currency: ptr("USD")},
		"unknown currency":     {Name: "C", ARRCents: ptr(int64(1)), Currency: ptr("XXQ")},
		"lower case":           {Name: "D", ARRCents: ptr(int64(1)), Currency: ptr("usd")},
		"negative":             {Name: "E", ARRCents: ptr(int64(-1)), Currency: ptr("USD")},
		"period":               {Name: "F", ContractStart: ptr("2026-05-02"), ContractEnd: ptr("2026-05-01")},
		"bad date":             {Name: "G", ContractStart: ptr("2026-13-01")},
	} {
		if _, err := r.svc.Create(r.ctx, a, in); code(err) == "" || code(err) == "conflict" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.svc.Create(r.ctx, a, customers.CreateInput{Name: "A", ARRCents: ptr(int64(100))}); code(err) != customers.CodeARRCurrencyPair {
		t.Fatalf("pair code: %v", err)
	}
}

// F14 8.4: arr_base_cents is the ARR itself when its currency is the workspace currency, else null until the rebase job (F14-U-10).
func TestArrBaseIsMaintainedOnCreateAndPatch(t *testing.T) {
	r := newRig(t, "base", people)
	a := r.actor("admin")
	same := r.create(t, "admin", customers.CreateInput{Name: "Same", ARRCents: ptr(int64(5000)), Currency: ptr("USD")})
	eur := r.create(t, "admin", customers.CreateInput{Name: "Eur", ARRCents: ptr(int64(7000)), Currency: ptr("EUR")})
	if string(keys(t, same)["arr_base"]) != `{"cents":5000,"currency":"USD"}` {
		t.Fatalf("same currency: %s", keys(t, same)["arr_base"])
	}
	if string(keys(t, eur)["arr_base"]) != "null" || string(keys(t, eur)["arr"]) != `{"cents":7000,"currency":"EUR"}` {
		t.Fatalf("other currency: base %s arr %s", keys(t, eur)["arr_base"], keys(t, eur)["arr"])
	}
	v, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: same.Slug(), ARRCents: customers.Some(ptr(int64(9000)))})
	if err != nil || string(keys(t, v)["arr_base"]) != `{"cents":9000,"currency":"USD"}` {
		t.Fatalf("patch arr: %v %s", err, keys(t, v)["arr_base"])
	}
	v, err = r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: same.Slug(), Currency: customers.Some(ptr("EUR"))})
	if err != nil || string(keys(t, v)["arr_base"]) != "null" {
		t.Fatalf("patch currency: %v %s", err, keys(t, v)["arr_base"])
	}
	// a job-set base survives a patch that does not touch arr or currency
	r.owner(t, `UPDATE customers SET arr_base_cents = 4242, arr_base_fx_version = 'v1' WHERE slug = 'eur'`)
	v, err = r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: "eur", Name: ptr("Eur Ltd")})
	if err != nil || string(keys(t, v)["arr_base"]) != `{"cents":4242,"currency":"USD"}` {
		t.Fatalf("unrelated patch must keep the base: %v %s", err, keys(t, v)["arr_base"])
	}
}

// The create and the patch response go through the same projection as GET: an actor without customer.financial.read gets no financial key even from
// the response of its own write of a non-financial field.
func TestWriteResponsesAreStrippedLikeGet(t *testing.T) {
	r := newRig(t, "wresp", people)
	c, err := r.svc.Create(r.ctx, r.actor("sales"), customers.CreateInput{Name: "Plain"})
	if err != nil {
		t.Fatal(err)
	}
	noFinancial(t, "create response", c)
	r.owner(t, `UPDATE customers SET arr_cents = 918273645, currency = 'USD', arr_base_cents = 918273645, contract_plan = 'topsecret' WHERE slug = 'plain'`)
	v, err := r.svc.Update(r.ctx, r.actor("sales"), customers.UpdateInput{Ref: "plain", Status: ptr(customers.StatusChurned)})
	if err != nil {
		t.Fatal(err)
	}
	noFinancial(t, "patch response", v)
	if raw := string(mustJSON(t, v)); contains(raw, "918273645") || contains(raw, "topsecret") {
		t.Fatalf("the patch response leaks a financial value: %s", raw)
	}
	a, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: "plain", Status: ptr(customers.StatusActive)})
	if err != nil || !a.Financial() {
		t.Fatalf("a financial reader's patch response carries the financial view: %v", err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// organization_id is a foreign key into the workspace's organizations: an unknown one is refused as a validation error (422), not a 500.
func TestCreateUnknownOrganizationIsAValidationError(t *testing.T) {
	r := newRig(t, "org", people)
	org := uid("no-such-org")
	_, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "Orgless", OrganizationID: &org})
	if err == nil {
		t.Fatal("accepted")
	}
	if ae := apperr.Wrap(err); ae.Status != 422 {
		t.Fatalf("status %d: %v", ae.Status, err)
	}
	if r.ownerInt(t, `SELECT count(*) FROM customers WHERE name = 'Orgless'`) != 0 {
		t.Fatal("a refused create must leave no row")
	}
}

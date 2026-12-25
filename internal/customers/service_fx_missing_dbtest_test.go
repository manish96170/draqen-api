//go:build dbtest

package customers_test

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// M2: missing_currencies needs an unrestricted customer.read AND an unrestricted customer.financial.read plan; PUT and the 409 current follow the same rule.
func TestFXMissingCurrenciesPutAndConflictNeedBothUnrestrictedPlans(t *testing.T) {
	pp := map[string][]authz.Cell{
		"nofin":        {cRead, cTier},
		"scopedfin":    {scoped(customers.AtomRead, uid("c/tscope")), cFinR, cTier},
		"unrestricted": {cRead, cFinR, cTier},
	}
	maps.Copy(pp, u05)
	m := &memFX{}
	r := newRigOpts(t, "fxmiss", pp, func(o *customers.Options) { o.FX = m })
	r.addARR(t, "Gbp", "GBP", 100)
	for tag, want := range map[string]bool{"nofin": false, "scopedfin": false, "unrestricted": true} {
		a := r.actor(tag)
		v, err := r.svc.PutFXRates(r.ctx, a, customers.FXInput{Base: "USD", Rates: nums("EUR", "0.9"), AsOf: ptr("2026-12-01")})
		if err != nil {
			t.Fatalf("%s: %v", tag, err)
		}
		_, has := keys(t, v)["missing_currencies"]
		if has != want {
			t.Errorf("%s: PUT missing_currencies present=%v want %v", tag, has, want)
		}
		zero := 0
		_, err = r.svc.PutFXRates(r.ctx, a, customers.FXInput{Base: "USD", Rates: nums("EUR", "0.8"), ExpectedVersion: &zero})
		ae, ok := err.(*apperr.Error)
		if !ok || ae.Status != 409 {
			t.Fatalf("%s: %v", tag, err)
		}
		cur, _ := json.Marshal(ae.Extensions["current"])
		var body map[string]json.RawMessage
		_ = json.Unmarshal(cur, &body)
		if _, has := body["missing_currencies"]; has != want {
			t.Errorf("%s: 409 current missing_currencies present=%v want %v: %s", tag, has, want, cur)
		}
		if len(body["rates"]) < 3 {
			t.Errorf("%s: a reader still sees the rates: %s", tag, cur)
		}
	}
}

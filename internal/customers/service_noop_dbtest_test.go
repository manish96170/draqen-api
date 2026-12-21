//go:build dbtest

package customers_test

import (
	"github.com/google/uuid"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// R3-4: a patch whose every supplied field equals the stored value changes nothing: no version bump, no event, no audit row, per field type.
func TestNoOpPatchPerFieldType(t *testing.T) {
	r := newRig(t, "noop", people)
	desc := &customers.RichText{Text: "hello"}
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme", Description: desc, WebsiteURL: ptr("https://a.example.test"), ContractPlan: ptr("pro")})
	none := r.create(t, "admin", customers.CreateInput{Name: "Plain"})
	owner := r.user("sales")
	t1 := r.tier(1)
	cases := map[string]customers.UpdateInput{
		"description same":      {Ref: c.Slug(), Description: customers.Some(&customers.RichText{Text: "hello"})},
		"description trimmed":   {Ref: c.Slug(), Description: customers.Some(&customers.RichText{Text: "  hello  "})},
		"description null null": {Ref: none.Slug(), Description: customers.Some[*customers.RichText](nil)},
		"description empty":     {Ref: none.Slug(), Description: customers.Some(&customers.RichText{})},
		"website same":          {Ref: c.Slug(), WebsiteURL: customers.Some(ptr("https://a.example.test"))},
		"website null null":     {Ref: none.Slug(), WebsiteURL: customers.Some[*string](nil)},
		"plan same":             {Ref: c.Slug(), ContractPlan: customers.Some(ptr("pro"))},
		"tier same":             {Ref: c.Slug(), Tier: customers.Some(&t1)},
		"owner null null":       {Ref: none.Slug(), Owner: customers.Some[*uuid.UUID](nil)},
		"name+status same":      {Ref: c.Slug(), Name: ptr("Acme"), Status: ptr(customers.StatusActive)},
	}
	_ = owner
	for name, in := range cases {
		before := r.ownerInt(t, `SELECT (SELECT count(*) FROM outbox WHERE workspace_id = $1) + (SELECT count(*) FROM audit_log WHERE workspace_id = $1)`, r.ws)
		v, err := r.svc.Update(r.ctx, r.actor("admin"), in)
		if err != nil || v.Version() != 1 {
			t.Errorf("%s: %v version %d", name, err, v.Version())
		}
		if after := r.ownerInt(t, `SELECT (SELECT count(*) FROM outbox WHERE workspace_id = $1) + (SELECT count(*) FROM audit_log WHERE workspace_id = $1)`, r.ws); after != before {
			t.Errorf("%s: a no-op patch emitted %d rows", name, after-before)
		}
	}
}

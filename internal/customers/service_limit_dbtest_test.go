//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// RULE-6: customers.max counts live, not merged, not archived rows; exceeding it is 402 entitlement_required.
func TestCreateStopsAtTheCustomerLimit(t *testing.T) {
	r := newRig(t, "limit", people)
	r.limit.Store(2)
	r.create(t, "admin", customers.CreateInput{Name: "One"})
	r.insertRaw(t, "Two", "")
	r.insertRaw(t, "Archived", "archived_at=now()")
	r.insertRaw(t, "Deleted", "deleted_at=now()")
	_, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "Three"})
	if code(err) != string(apperr.CodeEntitlementRequired) {
		t.Fatalf("over the limit: %v", err)
	}
	r.owner(t, `UPDATE customers SET deleted_at = now() WHERE slug = 'two'`)
	if _, err = r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "Three"}); err != nil {
		t.Fatalf("a deleted row frees a slot: %v", err)
	}
}

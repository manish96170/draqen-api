//go:build dbtest

package category_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/category"
)

func (r *rig) listed(t *testing.T, ws uuid.UUID, n string, id uuid.UUID) bool {
	t.Helper()
	rows, err := r.svc.List(r.ctx, customerActor(ws, n), category.ListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rows {
		if c.ID == id {
			return true
		}
	}
	return false
}

// The reader of a customer: a category scope narrows what that customer lists, the tier scope matches by the tier of the customer, a child
// category is narrowed by the scopes of its parent (RULE-3 chain) and the staff list is not narrowed.
func TestSetScopesNarrowsWhatCustomersListAndTheChainBelow(t *testing.T) {
	ws := wsID("sc-reader")
	r := newRig(t, ws)
	r.seedScopes(t, ws)
	p := r.scopedCat(t, ws, "Cat P", nil)
	kid := r.scopedCat(t, ws, "Kid cat", &p.ID)
	for _, n := range []string{"1", "2", "3"} {
		if !r.listed(t, ws, n, p.ID) || !r.listed(t, ws, n, kid.ID) {
			t.Fatalf("an unscoped category is listed for customer %s", n)
		}
	}
	p = r.mustScopes(t, ws, p, cust(ws, "1")).Category
	if !r.listed(t, ws, "1", p.ID) || r.listed(t, ws, "2", p.ID) || r.listed(t, ws, "3", p.ID) || r.listed(t, ws, "2", kid.ID) || !r.listed(t, ws, "1", kid.ID) {
		t.Fatal("the customer scope narrows the category and the child below it")
	}
	p = r.mustScopes(t, ws, p, tier(ws, "2")).Category
	if r.listed(t, ws, "1", p.ID) || r.listed(t, ws, "2", p.ID) || !r.listed(t, ws, "3", p.ID) || !r.listed(t, ws, "3", kid.ID) {
		t.Fatal("the tier scope matches the customer of the tier")
	}
	if rows, err := r.svc.List(r.ctx, actor(ws), category.ListQuery{}); err != nil || len(rows) != 2 {
		t.Fatalf("staff is never narrowed: %d %v", len(rows), err)
	}
	r.mustScopes(t, ws, p)
	if !r.listed(t, ws, "2", p.ID) {
		t.Fatal("clearing opens the category to every customer")
	}
}

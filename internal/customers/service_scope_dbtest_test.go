//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// R3-1: the scope is decided again on the locked row. Between the scope read and the lock another connection hands the slug to a customer outside
// the actor's scope, or deletes the row: the PATCH is the identical 404 and writes nothing.
func TestScopeIsRecheckedAfterTheLock(t *testing.T) {
	a, b := uid("toctou/a"), uid("toctou/b")
	pe := map[string][]authz.Cell{"am": {scoped(customers.AtomRead, a), scoped(customers.AtomEdit, a)}}
	for name, interleave := range map[string]string{
		"slug reassigned": `UPDATE customers SET slug = 'alpha-old' WHERE id = '` + a.String() + `'; UPDATE customers SET slug = 'alpha' WHERE id = '` + b.String() + `'`,
		"deleted":         `UPDATE customers SET deleted_at = now() WHERE id = '` + a.String() + `'`,
	} {
		r := newRig(t, "toctou-"+name[:3], pe)
		r.owner(t, `INSERT INTO customers (id, workspace_id, name, slug) VALUES ('`+a.String()+`', ':WS:', 'Alpha', 'alpha'), ('`+b.String()+`', ':WS:', 'Beta', 'beta')`)
		r.svc.SetAfterRead(func() { r.owner(t, interleave) })
		_, err := r.svc.Update(r.ctx, r.actor("am"), customers.UpdateInput{Ref: "alpha", Name: ptr("Hijacked")})
		_, missing := r.svc.Get(r.ctx, r.actor("am"), customers.GetQuery{Ref: uuid.NewString()})
		if code(err) != string(apperr.CodeNotFound) || problem(t, err) != problem(t, missing) {
			t.Fatalf("%s: %v", name, err)
		}
		if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE name = 'Hijacked' OR version <> 1`); n != 0 {
			t.Fatalf("%s: a refused patch wrote %d rows", name, n)
		}
	}
}

// R3-2: ids are looked up within the actor's scope first (out of scope or missing: the same 404 for every actor), then permissions (no read: 403).
// An actor with no customer.edit grant at all gets 403 for every id, existing or not.
func TestDenialOrdering(t *testing.T) {
	a, b := uid("order/a"), uid("order/b")
	pe := map[string][]authz.Cell{"noread": {scoped(customers.AtomEdit, a)}, "nogrant": {}, "am": {scoped(customers.AtomRead, a), scoped(customers.AtomEdit, a)}}
	r := newRig(t, "order", pe)
	r.owner(t, `INSERT INTO customers (id, workspace_id, name, slug) VALUES ('`+a.String()+`', ':WS:', 'Alpha', 'alpha'), ('`+b.String()+`', ':WS:', 'Beta', 'beta')`)
	patch := func(tag, ref string) error {
		_, err := r.svc.Update(r.ctx, r.actor(tag), customers.UpdateInput{Ref: ref, Name: ptr("X")})
		return err
	}
	nf, fb := string(apperr.CodeNotFound), string(apperr.CodeForbidden)
	for tag, want := range map[string]map[string]string{
		"noread":  {b.String(): nf, "beta": nf, uuid.NewString(): nf, a.String(): fb},
		"am":      {b.String(): nf, uuid.NewString(): nf},
		"nogrant": {b.String(): fb, uuid.NewString(): fb, a.String(): fb},
	} {
		for ref, c := range want {
			if got := code(patch(tag, ref)); got != c {
				t.Errorf("%s %s: %s, want %s", tag, ref, got, c)
			}
		}
	}
	if problem(t, patch("noread", b.String())) != problem(t, patch("noread", uuid.NewString())) {
		t.Error("out of scope and missing differ for an actor without read")
	}
}

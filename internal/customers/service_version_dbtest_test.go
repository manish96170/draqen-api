//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

func conflictBody(t *testing.T, err error) (cur json.RawMessage, ok bool) {
	t.Helper()
	ae, isErr := err.(*apperr.Error)
	if !isErr || ae.Code != apperr.CodeConflict {
		t.Fatalf("want a 409, got %v", err)
	}
	c, has := ae.Extensions["current"]
	if !has {
		return nil, false
	}
	raw, merr := json.Marshal(c)
	if merr != nil {
		t.Fatal(merr)
	}
	return raw, true
}

// expected_version is OPTIONAL in the contract (CustomerPatch has no required list; RULE-7): absent skips the check, a value below 1 is a validation
// error, a stale one is 409.
func TestExpectedVersionRules(t *testing.T) {
	r := newRig(t, "ev", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	a := r.actor("admin")
	for _, bad := range []int{0, -1} {
		if _, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: c.Slug(), ExpectedVersion: ptr(bad), Name: ptr("X")}); code(err) != "invalid" {
			t.Errorf("expected_version %d: %v", bad, err)
		}
	}
	if _, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: c.Slug(), Status: ptr(customers.StatusProspect)}); err != nil {
		t.Fatalf("PATCH without expected_version is allowed: %v", err)
	}
	if _, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: c.Slug(), ExpectedVersion: ptr(1), Name: ptr("Stale")}); code(err) != "conflict" {
		t.Fatalf("stale: %v", err)
	}
	v, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: c.Slug(), ExpectedVersion: ptr(2), Name: ptr("Fresh")})
	if err != nil || v.Version() != 3 {
		t.Fatalf("current version: %v", err)
	}
}

// The 409 body is gated by the SAME read decision as GET and projected by the same function: a financial reader gets the financial keys, an editor
// without customer.financial.read gets the stripped current object, and an actor whose read is refused gets a plain 409 with no object.
func TestConflictBodyFollowsTheReadDecision(t *testing.T) {
	pe := map[string][]authz.Cell{"admin": people["admin"], "sales": people["sales"], "editonly": {cEdit}, "scopedfin": {cRead, cEdit}}
	r := newRig(t, "evbody", pe)
	c := r.create(t, "admin", fin())
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Status: ptr(customers.StatusProspect)}); err != nil {
		t.Fatal(err)
	}
	stale := customers.UpdateInput{Ref: c.Slug(), ExpectedVersion: ptr(1), Name: ptr("X")}
	_, err := r.svc.Update(r.ctx, r.actor("admin"), stale)
	cur, ok := conflictBody(t, err)
	if !ok || !contains(string(cur), `"arr"`) {
		t.Fatalf("a financial reader's 409 must carry the financial view: %s", cur)
	}
	_, err = r.svc.Update(r.ctx, r.actor("sales"), stale)
	cur, ok = conflictBody(t, err)
	if !ok {
		t.Fatal("an actor that may read gets the current object")
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(cur, &m) != nil || m["version"] == nil {
		t.Fatalf("not an object: %s", cur)
	}
	for _, k := range financialKeys {
		if _, has := m[k]; has {
			t.Errorf("the 409 body of a non-financial reader has %q: %s", k, cur)
		}
	}
	for _, leak := range []string{"918273647", "enterprise"} {
		if contains(string(cur), leak) {
			t.Errorf("the 409 body leaks %q", leak)
		}
	}
	got, gerr := r.svc.Get(r.ctx, r.actor("sales"), customers.GetQuery{Ref: c.Slug()})
	if gerr != nil {
		t.Fatal(gerr)
	}
	want, _ := json.Marshal(got)
	if string(want) != string(cur) {
		t.Fatalf("the 409 body differs from GET:\n409: %s\nGET: %s", cur, want)
	}
	// a customer.edit-only actor cannot GET: it is refused (403) before the version is compared, so no 409 body can disclose the row
	if _, err = r.svc.Update(r.ctx, r.actor("editonly"), stale); code(err) != string(apperr.CodeForbidden) {
		t.Fatalf("edit-only actor: %v", err)
	}
}

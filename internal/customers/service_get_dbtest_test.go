//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func fin() customers.CreateInput {
	return customers.CreateInput{Name: "Rich", ARRCents: ptr(int64(918273647)), Currency: ptr("USD"), ContractPlan: ptr("enterprise"),
		ContractStart: ptr("2026-01-01"), ContractEnd: ptr("2026-12-31")}
}

func TestGetByUUIDAndSlug(t *testing.T) {
	r := newRig(t, "get", people)
	c := r.create(t, "admin", fin())
	for _, ref := range []string{c.ID().String(), c.Slug()} {
		v, err := r.svc.Get(r.ctx, r.actor("admin"), customers.GetQuery{Ref: ref})
		if err != nil || v.ID() != c.ID() {
			t.Fatalf("%s: %v", ref, err)
		}
	}
	if _, err := r.svc.Get(r.ctx, r.actor("admin"), customers.GetQuery{Ref: uuid.NewString()}); code(err) != string(apperr.CodeNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	if _, err := r.svc.Get(r.ctx, r.actor("admin"), customers.GetQuery{Ref: ""}); code(err) != "invalid" {
		t.Fatalf("empty ref: %v", err)
	}
}

// Acceptance: financial stripping. Without customer.financial.read the SERIALIZED JSON has no arr, arr_base or contract_* key (absent, not null).
func TestGetStripsFinancialKeysFromTheSerializedJSON(t *testing.T) {
	r := newRig(t, "strip", people)
	c := r.create(t, "admin", fin())
	for _, tag := range []string{"viewer", "sales"} {
		v, err := r.svc.Get(r.ctx, r.actor(tag), customers.GetQuery{Ref: c.Slug()})
		if err != nil {
			t.Fatal(err)
		}
		noFinancial(t, tag, v)
		if v.Financial() {
			t.Errorf("%s: Financial() is true", tag)
		}
		raw, _ := json.Marshal(v)
		for _, leak := range []string{"918273647", "enterprise", "2026-12-31", `"USD"`} {
			if contains(string(raw), leak) {
				t.Errorf("%s: the stripped JSON contains %q: %s", tag, leak, raw)
			}
		}
	}
	for _, tag := range []string{"admin", "finread"} {
		v, err := r.svc.Get(r.ctx, r.actor(tag), customers.GetQuery{Ref: c.Slug()})
		if err != nil || !v.Financial() {
			t.Fatalf("%s: %v", tag, err)
		}
		m := keys(t, v)
		for _, k := range financialKeys {
			if _, ok := m[k]; !ok {
				t.Errorf("%s: missing %q", tag, k)
			}
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// RULE-8: a merged-away customer is still returned by GET with merged_into_customer_id so old links redirect; a deleted one is 404.
func TestGetMergedStillReturnsAndDeletedIs404(t *testing.T) {
	r := newRig(t, "merged", people)
	target := r.create(t, "admin", customers.CreateInput{Name: "Target"})
	src := r.insertRaw(t, "Source", "merged_into_customer_id='"+target.ID().String()+"'")
	v, err := r.svc.Get(r.ctx, r.actor("admin"), customers.GetQuery{Ref: src.String()})
	if err != nil || string(keys(t, v)["merged_into_customer_id"]) != `"`+target.ID().String()+`"` {
		t.Fatalf("%v %s", err, keys(t, v)["merged_into_customer_id"])
	}
	del := r.insertRaw(t, "Deleted", "deleted_at=now()")
	if _, err = r.svc.Get(r.ctx, r.actor("admin"), customers.GetQuery{Ref: del.String()}); code(err) != string(apperr.CodeNotFound) {
		t.Fatalf("deleted: %v", err)
	}
}

// RULE-9: a UUID of another workspace is 404 for get and for patch, and a slug of another workspace never resolves.
func TestTenantIsolation(t *testing.T) {
	r := newRig(t, "iso", people)
	_, _, foreign := r.second(t, "iso2", "Foreign Co")
	a := r.actor("admin")
	if _, err := r.svc.Get(r.ctx, a, customers.GetQuery{Ref: foreign.String()}); code(err) != string(apperr.CodeNotFound) {
		t.Fatalf("get foreign id: %v", err)
	}
	if _, err := r.svc.Get(r.ctx, a, customers.GetQuery{Ref: "foreign-co"}); code(err) != string(apperr.CodeNotFound) {
		t.Fatalf("get foreign slug: %v", err)
	}
	if _, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: foreign.String(), Name: ptr("X")}); code(err) != string(apperr.CodeNotFound) {
		t.Fatalf("patch foreign id: %v", err)
	}
	if _, err := r.svc.Create(r.ctx, a, customers.CreateInput{Name: "Foreign Co"}); err != nil {
		t.Fatalf("a name of another workspace does not collide: %v", err)
	}
	p := newRig(t, "iso3", people)
	pg, err := p.svc.List(p.ctx, p.actor("admin"), customers.ListQuery{})
	if err != nil || len(pg.Nodes) != 0 {
		t.Fatalf("a workspace sees only its own rows: %v %d", err, len(pg.Nodes))
	}
}

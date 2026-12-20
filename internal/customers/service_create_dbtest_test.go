//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

func TestCreateAssignsTheDefaultTierAndSlug(t *testing.T) {
	r := newRig(t, "create", people)
	v, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "  Acme Corp  "})
	if err != nil {
		t.Fatal(err)
	}
	if v.Name() != "Acme Corp" || v.Slug() != "acme-corp" || v.Version() != 1 {
		t.Fatalf("%+v", v)
	}
	m := keys(t, v)
	if string(m["tier_id"]) != `"`+r.tier(1).String()+`"` || string(m["status"]) != `"active"` {
		t.Fatalf("tier %s status %s: RULE-2 default tier and active", m["tier_id"], m["status"])
	}
	other := r.tier(2)
	w := r.create(t, "admin", customers.CreateInput{Name: "Beta", TierID: &other, Status: customers.StatusProspect})
	if string(keys(t, w)["tier_id"]) != `"`+other.String()+`"` {
		t.Fatal("explicit tier ignored")
	}
}

func TestCreateNameIsUniqueCaseInsensitively(t *testing.T) {
	r := newRig(t, "name", people)
	r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	for _, n := range []string{"acme", "ACME", " Acme "} {
		_, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: n})
		if code(err) != customers.CodeNameTaken {
			t.Fatalf("%q: %v", n, err)
		}
	}
	id := r.insertRaw(t, "Gone", "deleted_at=now()")
	_ = id
	if _, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "gone"}); err != nil {
		t.Fatalf("a deleted customer must not hold its name: %v", err)
	}
	r.insertRaw(t, "Merged Away", "merged_into_customer_id=(SELECT id FROM customers LIMIT 1)")
	if _, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "merged away"}); err != nil {
		t.Fatalf("a merged customer must not hold its name: %v", err)
	}
}

func TestCreateSlugReservedAndTaken(t *testing.T) {
	r := newRig(t, "slug", people)
	for name, want := range map[string]string{"Groups": "groups-1", "Import": "import-1", "Me": "me-1"} {
		if v := r.create(t, "admin", customers.CreateInput{Name: name}); v.Slug() != want {
			t.Fatalf("%s: slug %q, want %q", name, v.Slug(), want)
		}
	}
	a := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	b := r.create(t, "admin", customers.CreateInput{Name: "Acme!"})
	if a.Slug() != "acme" || b.Slug() != "acme-2" {
		t.Fatalf("%q %q", a.Slug(), b.Slug())
	}
	if _, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "Other", Slug: "acme"}); code(err) != customers.CodeSlugTaken {
		t.Fatalf("explicit slug taken: %v", err)
	}
	if _, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "Bad", Slug: "Bad Slug"}); code(err) != "invalid" {
		t.Fatalf("bad slug: %v", err)
	}
}

func TestCreateOwnerMustBeAnActiveInternalMember(t *testing.T) {
	r := newRig(t, "owner", people)
	good, bad := r.user("sales"), uid("stranger")
	if v := r.create(t, "admin", customers.CreateInput{Name: "A", OwnerID: &good}); string(keys(t, v)["owner_id"]) != `"`+good.String()+`"` {
		t.Fatal("owner dropped")
	}
	if _, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "B", OwnerID: &bad}); code(err) != customers.CodeOwnerNotInternal {
		t.Fatalf("%v", err)
	}
	r.owner(t, `UPDATE workspace_members SET status = 'suspended' WHERE user_id = '`+good.String()+`'`)
	if _, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "C", OwnerID: &good}); code(err) != customers.CodeOwnerNotInternal {
		t.Fatalf("a suspended member cannot own: %v", err)
	}
}

func TestCreateTierFromAnotherWorkspaceIsRefused(t *testing.T) {
	r := newRig(t, "tierws", people)
	_, foreign, _ := r.second(t, "tierws2", "Elsewhere")
	_, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "X", TierID: &foreign})
	if code(err) != customers.CodeTierUnavailable {
		t.Fatalf("%v", err)
	}
}

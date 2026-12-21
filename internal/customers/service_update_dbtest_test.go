//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestUpdateIsPartialAndBumpsTheVersion(t *testing.T) {
	r := newRig(t, "patch", people)
	owner := r.user("sales")
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme", WebsiteURL: ptr("https://acme.example.test"), ContractPlan: ptr("pro")})
	v, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Owner: customers.Some(&owner), Status: ptr(customers.StatusChurned)})
	if err != nil {
		t.Fatal(err)
	}
	m := keys(t, v)
	if v.Version() != 2 || string(m["status"]) != `"churned"` || string(m["owner_id"]) != `"`+owner.String()+`"` {
		t.Fatalf("%+v", m)
	}
	if string(m["website_url"]) != `"https://acme.example.test"` || string(m["contract_plan"]) != `"pro"` || v.Name() != "Acme" {
		t.Fatalf("an absent field must be left alone: %s", m["website_url"])
	}
	v, err = r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), WebsiteURL: customers.Some[*string](nil), Owner: customers.Some[*uuid.UUID](nil)})
	if err != nil || string(keys(t, v)["website_url"]) != "null" || string(keys(t, v)["owner_id"]) != "null" {
		t.Fatalf("null clears: %v", err)
	}
	same, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Name: ptr("Acme")})
	if err != nil || same.Version() != 3 {
		t.Fatalf("a patch that changes nothing must not bump the version: %v v%d", err, same.Version())
	}
}

func TestUpdateRenameKeepsNameUnique(t *testing.T) {
	r := newRig(t, "rename", people)
	a := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	r.create(t, "admin", customers.CreateInput{Name: "Beta"})
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: a.Slug(), Name: ptr("beta")}); code(err) != customers.CodeNameTaken {
		t.Fatalf("%v", err)
	}
	if v, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: a.Slug(), Name: ptr("ACME")}); err != nil || v.Name() != "ACME" {
		t.Fatalf("changing the case of its own name: %v", err)
	}
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: a.Slug(), Slug: ptr("beta")}); code(err) != customers.CodeSlugTaken {
		t.Fatalf("slug: %v", err)
	}
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: a.Slug(), Slug: ptr("groups")}); code(err) != "reserved" {
		t.Fatalf("reserved slug: %v", err)
	}
}

// Tier and owner references are validated inside the workspace: another workspace's tier or a non-member owner is refused, null clears the tier.
func TestUpdateValidatesTierAndOwner(t *testing.T) {
	r := newRig(t, "refs", people)
	_, foreign, _ := r.second(t, "refs2", "Elsewhere")
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Tier: customers.Some(&foreign)}); code(err) != customers.CodeTierUnavailable {
		t.Fatalf("foreign tier: %v", err)
	}
	stranger := uid("nobody")
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Owner: customers.Some(&stranger)}); code(err) != customers.CodeOwnerNotInternal {
		t.Fatalf("owner: %v", err)
	}
	t2 := r.tier(2)
	v, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Tier: customers.Some(&t2)})
	if err != nil || string(keys(t, v)["tier_id"]) != `"`+t2.String()+`"` {
		t.Fatalf("%v", err)
	}
	if v, err = r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Tier: customers.Some[*uuid.UUID](nil)}); err != nil || string(keys(t, v)["tier_id"]) != "null" {
		t.Fatalf("clear tier: %v", err)
	}
}

// RULE-4: archived is set by archive only; an archived customer's status cannot be changed here; a merged-away customer cannot be edited (RULE-8).
func TestUpdateStatusGuards(t *testing.T) {
	r := newRig(t, "status", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Status: ptr("archived")}); code(err) != "invalid" {
		t.Fatalf("archived through patch: %v", err)
	}
	arch := r.insertRaw(t, "Old", "archived_at=now();status='archived'")
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: arch.String(), Status: ptr("active")}); code(err) != customers.CodeArchived {
		t.Fatalf("archived status change: %v", err)
	}
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: arch.String(), WebsiteURL: customers.Some(ptr("https://old.example.test"))}); err != nil {
		t.Fatalf("a field edit of an archived customer: %v", err)
	}
	src := r.insertRaw(t, "Source", "merged_into_customer_id='"+c.ID().String()+"'")
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: src.String(), Name: ptr("New")}); code(err) != customers.CodeMerged {
		t.Fatalf("merged: %v", err)
	}
	del := r.insertRaw(t, "Deleted", "deleted_at=now()")
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: del.String(), Name: ptr("New")}); code(err) != string(apperr.CodeNotFound) {
		t.Fatalf("deleted: %v", err)
	}
}

// RULE-3 on the merged row: the pair and the period are checked against the stored values, not only the patch.
func TestUpdateChecksTheMergedFinancialRow(t *testing.T) {
	r := newRig(t, "mergedfin", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme", ARRCents: ptr(int64(10)), Currency: ptr("USD"), ContractStart: ptr("2026-06-01")})
	a := r.actor("admin")
	if _, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: c.Slug(), Currency: customers.Some[*string](nil)}); code(err) != customers.CodeARRCurrencyPair {
		t.Fatalf("clearing only the currency: %v", err)
	}
	if _, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: c.Slug(), ContractEnd: customers.Some(ptr("2026-05-01"))}); code(err) != "invalid" {
		t.Fatalf("end before the stored start: %v", err)
	}
	v, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: c.Slug(), ARRCents: customers.Some[*int64](nil), Currency: customers.Some[*string](nil)})
	if err != nil || string(keys(t, v)["arr"]) != "null" || string(keys(t, v)["arr_base"]) != "null" {
		t.Fatalf("clear both: %v", err)
	}
}

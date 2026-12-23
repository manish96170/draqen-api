//go:build dbtest

package customers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

func (r *rig) domain(t *testing.T, cust, d string) {
	t.Helper()
	r.owner(t, `INSERT INTO customer_domains (id, workspace_id, customer_id, domain) VALUES (gen_random_uuid(), ':WS:', '`+cust+`', '`+d+`')`)
}

// R3: CustomerSnap.domains (events.md 247, required, str[]) is in every customer.created / customer.updated payload, sorted, [] when none: from the tier move
// (one grouped read per batch), archive, restore, patch and create.
func TestCustomerSnapshotsCarryDomains(t *testing.T) {
	r := newRig(t, "r3snap", u05)
	a := r.insertRaw(t, "A", "tier_id='"+r.tier(2).String()+"'")
	b := r.insertRaw(t, "B", "tier_id='"+r.tier(2).String()+"'")
	r.domain(t, a.String(), "zeta.example.test")
	r.domain(t, a.String(), "alpha.example.test")
	if err := r.svc.ArchiveTier(r.ctx, r.actor("admin"), customers.ArchiveTierInput{Ref: "silver", MoveTo: ptr(r.tier(1))}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{a.String(): `["alpha.example.test","zeta.example.test"]`, b.String(): `[]`}
	check := func(what string) { r.checkDomains(t, what, want) }
	check("move")
	if evs, _ := r.envelopes(t, "customer.updated"); len(evs) != 2 {
		t.Fatalf("%d moved customers' events, want 2", len(evs))
	}
	r.owner(t, `DELETE FROM outbox`)
	if _, err := r.svc.Archive(r.ctx, r.actor("admin"), customers.LifeInput{Ref: a.String()}); err != nil {
		t.Fatal(err)
	}
	check("archive")
	r.owner(t, `DELETE FROM outbox`)
	if _, err := r.svc.Restore(r.ctx, r.actor("admin"), customers.LifeInput{Ref: a.String()}); err != nil {
		t.Fatal(err)
	}
	check("restore")
	r.owner(t, `DELETE FROM outbox`)
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: b.String(), Name: ptr("B2")}); err != nil {
		t.Fatal(err)
	}
	check("patch")
	c := r.create(t, "admin", customers.CreateInput{Name: "Fresh"})
	evs, _ := r.envelopes(t, "customer.created")
	var snap struct {
		Domains json.RawMessage `json:"domains"`
	}
	_ = json.Unmarshal(evs[len(evs)-1].Payload["customer"], &snap)
	if string(snap.Domains) != "[]" {
		t.Errorf("create: domains %s for %s", snap.Domains, c.ID())
	}
}

// checkDomains asserts that every customer.updated event staged so far names a known customer and carries exactly its domains.
func (r *rig) checkDomains(t *testing.T, what string, want map[string]string) {
	t.Helper()
	evs, _ := r.envelopes(t, "customer.updated")
	seen := 0
	for _, e := range evs {
		var c struct {
			ID      string          `json:"id"`
			Domains json.RawMessage `json:"domains"`
		}
		if json.Unmarshal(e.Payload["customer"], &c) != nil {
			t.Fatal("no customer in payload")
		}
		w, ok := want[c.ID]
		if !ok {
			t.Errorf("%s: event for unknown customer %s", what, c.ID)
			continue
		}
		seen++
		if got := strings.ReplaceAll(string(c.Domains), " ", ""); got != w {
			t.Errorf("%s: %s domains %s, want %s", what, c.ID, got, w)
		}
	}
	if seen == 0 || what == "move" && seen != 2 {
		t.Errorf("%s: %d events carry domains", what, seen)
	}
}

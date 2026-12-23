//go:build dbtest

package customers_test

import (
	"fmt"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// P1-1: soft-deleted, archived and merged-away customers still name the tier, so they count and they move.
func TestTierArchiveCountsAndMovesDeletedArchivedAndMergedCustomers(t *testing.T) {
	r := newRig(t, "p11", u05)
	silver := "tier_id='" + r.tier(2).String() + "'"
	del := r.insertRaw(t, "Deleted", silver+";deleted_at=now()")
	arch := r.insertRaw(t, "Arch", silver+";archived_at=now();status='archived'")
	r.insertRaw(t, "Merged", silver+";merged_into_customer_id='"+arch.String()+"'")
	if err := r.svc.ArchiveTier(r.ctx, r.actor("admin"), customers.ArchiveTierInput{Ref: "silver"}); code(err) != customers.CodeMoveRequired {
		t.Fatalf("a deleted customer still names the tier: %v", err)
	}
	if err := r.svc.ArchiveTier(r.ctx, r.actor("admin"), customers.ArchiveTierInput{Ref: "silver", MoveTo: ptr(r.tier(1))}); err != nil {
		t.Fatal(err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE tier_id = $1`, r.tier(2)); n != 0 {
		t.Fatalf("%d customers left on the archived tier", n)
	}
	r.owner(t, `UPDATE customers SET deleted_at = NULL WHERE id = '`+del.String()+`'`)
	if got := r.ownerStr(t, `SELECT tier_id::text FROM customers WHERE id = $1`, del); got != r.tier(1).String() {
		t.Fatalf("the restored customer is on %s", got)
	}
}

// P1-2: every live moved customer gets customer.updated (changed tier_id) and customer.tier_changed in the same transaction, across batches.
func TestTierArchiveStagesPerCustomerEventsAcrossBatches(t *testing.T) {
	r := newRig(t, "p12", u05)
	r.owner(t, fmt.Sprintf(`INSERT INTO customers (id, workspace_id, name, slug, tier_id)
SELECT md5(':WS:' || 'm' || g)::uuid, ':WS:', 'M ' || g, 'm-' || g, '%s' FROM generate_series(1, 1100) g`, r.tier(2)))
	r.insertRaw(t, "Gone", "tier_id='"+r.tier(2).String()+"';deleted_at=now()")
	if err := r.svc.ArchiveTier(r.ctx, r.actor("admin"), customers.ArchiveTierInput{Ref: "silver", MoveTo: ptr(r.tier(1))}); err != nil {
		t.Fatal(err)
	}
	up, raws := r.envelopes(t, "customer.updated")
	tc, _ := r.envelopes(t, "customer.tier_changed")
	if len(up) != 1100 || len(tc) != 1100 {
		t.Fatalf("updated %d tier_changed %d, want 1100 each (the deleted customer is moved silently)", len(up), len(tc))
	}
	if !contains(raws[0], `"tier_id"`) || !contains(raws[0], r.tier(1).String()) {
		t.Errorf("%s", raws[0])
	}
	ev, _ := r.envelopes(t, "customer_tier.archived")
	if string(ev[0].Payload["moved_customer_count"]) != "1101" {
		t.Errorf("moved count %s", ev[0].Payload["moved_customer_count"])
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM outbox WHERE type = 'customer.tier_changed' AND ordering_key IS NOT NULL`); n != 1100 {
		t.Errorf("%d", n)
	}
}

// P1-6 and P2-2: a tier manager without customer.read gets nothing back from a write: refused before any write (as createCustomer), so neither a no-op
// body nor a stale 409 `current` can disclose a tier ListTiers would deny.
func TestTierManagerWithoutReadGetsNoBodyFromWrites(t *testing.T) {
	r := newRig(t, "p16", u05)
	fb := string(apperr.CodeForbidden)
	if _, err := r.svc.ListTiers(r.ctx, r.actor("tier"), false); code(err) != fb {
		t.Fatalf("list: %v", err)
	}
	noop, stale := customers.TierInput{Ref: "gold", Name: ptr("Gold")}, customers.TierInput{Ref: "gold", Name: ptr("Z"), ExpectedVersion: ptr(99)}
	for name, in := range map[string]customers.TierInput{"no-op": noop, "stale": stale} {
		v, err := r.svc.UpdateTier(r.ctx, r.actor("tier"), in)
		if code(err) != fb || v.ID.String() != "00000000-0000-0000-0000-000000000000" {
			t.Errorf("%s: %v %v", name, err, v)
		}
	}
	if _, err := r.svc.CreateTier(r.ctx, r.actor("tier"), customers.TierInput{Key: ptr("x"), Name: ptr("X")}); code(err) != fb {
		t.Errorf("create: %v", err)
	}
}

// P2-1: tiers are workspace config; a staff actor with a customer-scoped read grant lists them, the counts limited to what the grant reads.
func TestScopedReaderListsTiersWithVisibleCounts(t *testing.T) {
	r := newRig(t, "tscope", u05)
	mine := r.create(t, "admin", customers.CreateInput{Name: "Mine"})
	r.create(t, "admin", customers.CreateInput{Name: "Theirs"})
	r.owner(t, `UPDATE customers SET id = '`+uid("c/tscope").String()+`' WHERE slug = 'mine'`)
	l, err := r.svc.ListTiers(r.ctx, r.actor("scopedread"), false)
	if err != nil || len(l.Nodes) != 2 || l.Nodes[0].CustomerCount == nil || *l.Nodes[0].CustomerCount != 1 {
		t.Fatalf("%v %+v", err, l)
	}
	_ = mine
}

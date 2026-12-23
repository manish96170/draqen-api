//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestTierSerializedKeysAreTheContractKeys(t *testing.T) {
	r := newRig(t, "tkeys", u05)
	v, err := r.svc.CreateTier(r.ctx, r.actor("admin"), customers.TierInput{Key: ptr("bronze"), Name: ptr("Bronze")})
	if err != nil {
		t.Fatal(err)
	}
	m := keys(t, v)
	for _, k := range []string{"id", "key", "name", "color", "sort_key", "sla_policy_id", "sla_calendar_id", "is_default", "customer_count", "archived_at", "version"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %q", k)
		}
	}
	if len(m) != 11 {
		t.Errorf("%d keys", len(m))
	}
	l, err := r.svc.ListTiers(r.ctx, r.actor("tier"), false) // no customer.read: 403
	if code(err) != string(apperr.CodeForbidden) {
		t.Errorf("tier-only actor list: %v %v", l, err)
	}
}

func TestTiersListSortedWithCountsAndArchivedSwitch(t *testing.T) {
	r := newRig(t, "tlist", u05)
	r.create(t, "admin", customers.CreateInput{Name: "A", TierID: ptr(r.tier(1))})
	r.create(t, "admin", customers.CreateInput{Name: "B", TierID: ptr(r.tier(1))})
	r.tierRow(t, "old", "archived_at=now()")
	l, err := r.svc.ListTiers(r.ctx, r.actor("viewer"), false)
	if err != nil || len(l.Nodes) != 2 || l.Nodes[0].Key != "gold" || *l.Nodes[0].CustomerCount != 2 || *l.Nodes[1].CustomerCount != 0 {
		t.Fatalf("%v %+v", err, l)
	}
	l, _ = r.svc.ListTiers(r.ctx, r.actor("viewer"), true)
	if len(l.Nodes) != 3 {
		t.Fatalf("include archived: %d", len(l.Nodes))
	}
}

func TestTierWritesNeedTheManageAtom(t *testing.T) {
	r := newRig(t, "tauth", u05)
	for _, tag := range []string{"editor", "viewer", "nogrant"} {
		if _, err := r.svc.CreateTier(r.ctx, r.actor(tag), customers.TierInput{Key: ptr("x"), Name: ptr("X")}); code(err) != string(apperr.CodeForbidden) {
			t.Errorf("%s create: %v", tag, err)
		}
		if _, err := r.svc.UpdateTier(r.ctx, r.actor(tag), customers.TierInput{Ref: "gold", Name: ptr("G")}); code(err) != string(apperr.CodeForbidden) {
			t.Errorf("%s update: %v", tag, err)
		}
		if err := r.svc.ArchiveTier(r.ctx, r.actor(tag), customers.ArchiveTierInput{Ref: "silver"}); code(err) != string(apperr.CodeForbidden) {
			t.Errorf("%s archive: %v", tag, err)
		}
	}
	if evs, _ := r.envelopes(t, "customer_tier.created"); len(evs) != 0 {
		t.Fatal("event staged by a refused write")
	}
}

func TestDefaultTierIsUniqueAndTheCreateDefault(t *testing.T) {
	r := newRig(t, "tdef", u05)
	n, err := r.svc.CreateTier(r.ctx, r.actor("admin"), customers.TierInput{Key: ptr("plat"), Name: ptr("Plat"), IsDefault: ptr(true)})
	if err != nil || !n.IsDefault {
		t.Fatal(err)
	}
	if got := r.ownerInt(t, `SELECT count(*) FROM customer_tiers WHERE is_default AND archived_at IS NULL`); got != 1 {
		t.Fatalf("%d defaults", got)
	}
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"}) // RULE-2: the default tier
	if got := r.ownerStr(t, `SELECT tier_id::text FROM customers WHERE id = $1`, c.ID()); got != n.ID.String() {
		t.Fatalf("tier %s", got)
	}
	up, _ := r.envelopes(t, "customer_tier.updated")
	if len(up) != 1 {
		t.Fatalf("%d updated events (the old default)", len(up))
	}
	if _, err = r.svc.CreateTier(r.ctx, r.actor("admin"), customers.TierInput{Key: ptr("plat"), Name: ptr("Again")}); code(err) != customers.CodeTierKeyTaken {
		t.Errorf("dup key: %v", err)
	}
}

func TestUpdateTierKeyImmutableVersionAndNoop(t *testing.T) {
	r := newRig(t, "tupd", u05)
	if _, err := r.svc.UpdateTier(r.ctx, r.actor("admin"), customers.TierInput{Ref: "gold", Key: ptr("other")}); code(err) != customers.CodeKeyImmutable {
		t.Errorf("key: %v", err)
	}
	v, err := r.svc.UpdateTier(r.ctx, r.actor("admin"), customers.TierInput{Ref: "gold", Name: ptr("Gold+"), ExpectedVersion: ptr(1)})
	if err != nil || v.Version != 2 || v.Name != "Gold+" {
		t.Fatal(err, v)
	}
	_, err = r.svc.UpdateTier(r.ctx, r.actor("admin"), customers.TierInput{Ref: "gold", Name: ptr("x"), ExpectedVersion: ptr(1)})
	var ae *apperr.Error
	if code(err) != string(apperr.CodeConflict) || !asApp(err, &ae) || ae.Extensions["current"] == nil {
		t.Errorf("stale: %v", err)
	}
	if _, err = r.svc.UpdateTier(r.ctx, r.actor("admin"), customers.TierInput{Ref: "gold", Name: ptr("Gold+")}); err != nil {
		t.Fatal(err)
	}
	if evs, _ := r.envelopes(t, "customer_tier.updated"); len(evs) != 1 {
		t.Fatalf("%d updated events, want 1 (the no-op emits none)", len(evs))
	}
}

func TestArchiveTierNeedsAMoveTargetAndMovesInOneTransaction(t *testing.T) {
	r := newRig(t, "tarch", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme", TierID: ptr(r.tier(2))})
	if err := r.svc.ArchiveTier(r.ctx, r.actor("admin"), customers.ArchiveTierInput{Ref: "silver"}); code(err) != customers.CodeMoveRequired {
		t.Fatalf("no target: %v", err)
	}
	if err := r.svc.ArchiveTier(r.ctx, r.actor("admin"), customers.ArchiveTierInput{Ref: "silver", MoveTo: ptr(r.tier(2))}); code(err) != customers.CodeTierUnavailable {
		t.Fatalf("self target: %v", err)
	}
	if got := r.ownerInt(t, `SELECT count(*) FROM customer_tiers WHERE archived_at IS NOT NULL`); got != 0 {
		t.Fatal("archived despite refusal")
	}
	if err := r.svc.ArchiveTier(r.ctx, r.actor("admin"), customers.ArchiveTierInput{Ref: "silver", MoveTo: ptr(r.tier(1))}); err != nil {
		t.Fatal(err)
	}
	if got := r.ownerStr(t, `SELECT tier_id::text FROM customers WHERE id = $1`, c.ID()); got != r.tier(1).String() {
		t.Fatalf("moved to %s", got)
	}
	ev, _ := r.envelopes(t, "customer_tier.archived")
	if len(ev) != 1 || string(ev[0].Payload["moved_customer_count"]) != "1" {
		t.Fatalf("%+v", ev)
	}
	if err := r.svc.ArchiveTier(r.ctx, r.actor("admin"), customers.ArchiveTierInput{Ref: "silver"}); code(err) != customers.CodeTierArchived {
		t.Errorf("twice: %v", err)
	}
	r.tierRow(t, "empty", "")
	if err := r.svc.ArchiveTier(r.ctx, r.actor("admin"), customers.ArchiveTierInput{Ref: "empty"}); err != nil {
		t.Errorf("empty tier needs no target: %v", err)
	}
}

func TestCustomerCannotTakeAnArchivedTier(t *testing.T) {
	r := newRig(t, "tuse", u05)
	r.tierRow(t, "gone", "archived_at=now()")
	_, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "A", TierID: ptr(uid("tier/tusegone"))})
	if code(err) != customers.CodeTierUnavailable {
		t.Fatal(err)
	}
}

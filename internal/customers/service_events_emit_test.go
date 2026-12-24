package customers

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// The fake transaction runs no SQL, so the audit row (written before the ordering key is built) is switched off in this catalogue view and stripped from the event:
// what is under test is the ordering and validation of Emit, which refuse a customer-ordered event without Scope.CustomerID.
func TestCustomerVisibilityEventPassesEmitValidation(t *testing.T) {
	cat := func(typ string) (events.CatEvent, bool) {
		e, ok := eventcat.Lookup(typ)
		return events.CatEvent{Type: e.Type, Visibility: e.Visibility, Idempotency: e.Idempotency, Ordering: e.Ordering, Audit: false, Topics: e.Topics}, ok
	}
	actor := reqctx.Actor{WorkspaceID: uuid.New(), UserID: uuid.New(), MemberType: "internal", ActorType: "user"}
	ctx := events.WithDeps(reqctx.WithActor(context.Background(), actor), events.Deps{Catalogue: cat})
	var emitErr error
	_ = (&testkit.DB{As: actor}).WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		ev := EventVisibilityChanged(VisibilityChange{CustomerID: uuid.New(), FilterChanged: true})
		ev.Audit = nil
		emitErr = events.From(tx).Emit(ctx, ev)
		return nil
	})
	if emitErr != nil {
		t.Fatalf("Emit refused the customer-scope event: %v", emitErr)
	}
}

func TestFXRatesUpdatedFromCarriesThePreviousBase(t *testing.T) {
	ev := EventFXRatesUpdated(uuid.New(), 3, "USD", "2026-11-01", 3, "fx2", 0, "EUR", "fx1")
	if ev.UpdatedFrom["base"] != "EUR" || ev.UpdatedFrom["fx_version"] != "fx1" || ev.Payload.(map[string]any)["base"] != "USD" {
		t.Fatalf("updated_from %v payload %v", ev.UpdatedFrom, ev.Payload)
	}
}

// customer.merge_finalized has consumer RT (events.md 4: RT writes a change_log row), so it stages an update of the target customer, the entity it is keyed on.
func TestMergeFinalizedStagesAnInvalidationForSync(t *testing.T) {
	m := MergeRef{MergeID: uuid.New(), SourceID: uuid.New(), TargetID: uuid.New()}
	ev := EventMergeFinalized(m, time.Now())
	if ev.Change == nil || ev.Change.Action != "update" || ev.Change.EntityType != EntityType || ev.Entity.ID != m.TargetID {
		t.Fatalf("change %+v entity %v", ev.Change, ev.Entity.ID)
	}
}

// Every constructor whose catalogue consumers include RT must stage a change row. Exceptions are explicit.
func TestEveryRTEventStagesAChange(t *testing.T) {
	for _, ev := range constructorCases() {
		cat, ok := eventcat.Lookup(ev.Type)
		if !ok || !slices.Contains(cat.Consumers, "RT") {
			continue
		}
		if ev.Change == nil {
			t.Errorf("%s has consumer RT but stages no change_log row", ev.Type)
		}
	}
}

// merged and merge_reverted stage the target update (WH Customer/update target). The source row (remove on merge, create on revert) cannot be staged yet:
// events.Event has one ChangeSpec and the Unit stages one change_log row per Emit (platform, lane A).
func TestMergeEventsStageTheTargetUpdate(t *testing.T) {
	m := MergeRef{MergeID: uuid.New(), SourceID: uuid.New(), TargetID: uuid.New()}
	for _, ev := range []events.Event{EventMerged(m, MergeMoved{}, MergeSkipped{}, nil, time.Now()), EventMergeReverted(m, MergeRestored{}, 0)} {
		if ev.Change == nil || ev.Change.Action != "update" || ev.Entity.ID != m.TargetID {
			t.Errorf("%s: change %+v entity %v", ev.Type, ev.Change, ev.Entity.ID)
		}
	}
}

// A project link changes an existing customer: both events stage an `update` of the customer entity (never `create`).
func TestProjectLinkEventsStageAnUpdateOfTheCustomer(t *testing.T) {
	c := Customer{ID: uuid.New(), Slug: "acme", Version: 1}
	for _, typ := range []string{evProjectLinked, evProjectUnlink} {
		ev := EventProjectLink(typ, c, uuid.New())
		if ev.Change == nil || ev.Change.Action != "update" || ev.Change.EntityType != EntityType {
			t.Errorf("%s: change %+v", typ, ev.Change)
		}
	}
}

// Contact changes are staged on the contact entity (customer_contact, the contact id). A move keeps the contact: removed(old) + added(new) of one id in one tx
// coalesce per (entity, id) with the last action winning, so remove+create would end as a create. Both sides of a move stage `update`; a plain removal stages `remove`.
func TestContactChangeActions(t *testing.T) {
	contact, from, to, write := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	snap := ContactSnap{ID: contact, CustomerID: to, Email: "a@b.c", Name: "A", Role: "customer_user"}
	cases := []struct {
		name string
		ev   events.Event
		want string
	}{
		{"plain removal", EventContactRemoved("log", contact, from, write), "remove"},
		{"move out", EventContactMovedOut(contact, from, write), "update"},
		{"move in", EventContactMovedIn(snap, "manual", "active", write), "update"},
	}
	for _, c := range cases {
		if c.ev.Change == nil || c.ev.Change.Action != c.want || c.ev.Change.EntityType != ContactEntityType || c.ev.Entity.ID != contact {
			t.Errorf("%s: change %+v entity %v", c.name, c.ev.Change, c.ev.Entity.ID)
		}
	}
	if cases[1].ev.Type != "customer.contact_removed" || cases[2].ev.Type != "customer.contact_added" {
		t.Errorf("move events are %s and %s", cases[1].ev.Type, cases[2].ev.Type)
	}
	if cases[1].ev.Audit.Level != "security" || cases[2].ev.Audit.Level != "security" {
		t.Error("a contact move is a security-level audit (F14 6.4)")
	}
}

package customers

import (
	"context"
	"testing"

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
	ev := EventFXRatesUpdated(uuid.New(), "USD", "2026-11-01", 3, "fx2", 0, "EUR", "fx1")
	if ev.UpdatedFrom["base"] != "EUR" || ev.UpdatedFrom["fx_version"] != "fx1" || ev.Payload.(map[string]any)["base"] != "USD" {
		t.Fatalf("updated_from %v payload %v", ev.UpdatedFrom, ev.Payload)
	}
}

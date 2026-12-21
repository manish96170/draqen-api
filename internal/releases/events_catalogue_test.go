package releases_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/releases"
)

func cat(typ string) (events.CatEvent, bool) {
	e, ok := eventcat.Lookup(typ)
	return events.CatEvent{Type: e.Type, Visibility: e.Visibility, Idempotency: e.Idempotency, Ordering: e.Ordering, Audit: e.Audit, Topics: e.Topics}, ok
}

// The catalogue orders every release.* event by the release itself (ordering E, owner decision B64-REL1): a version of any scope stages its events
// with no team in Scope, and the platform accepts them. If the catalogue goes back to team ordering this test fails.
func TestCatalogueOrdersReleaseEventsByEntity(t *testing.T) {
	for _, typ := range []string{"release.created", "release.updated", "release.state_changed", "release.released", "release.deleted"} {
		if c, ok := cat(typ); !ok || c.Ordering != "E" {
			t.Fatalf("%s: ordering %q (found %v), Versions.stage assumes E", typ, c.Ordering, ok)
		}
	}
	ws := uuid.New()
	actor := reqctx.Actor{WorkspaceID: ws, UserID: uuid.New(), MemberType: "internal", ActorType: "user"}
	ctx := events.WithDeps(reqctx.WithActor(context.Background(), actor), events.Deps{Catalogue: cat})
	var emitErr error
	_ = (&testkit.DB{As: actor}).WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		id := uuid.New()
		emitErr = releases.UnitEventsForTest().Emit(ctx, tx, events.Event{Type: "release.created", Entity: events.EntityRef{Type: "release", ID: id},
			Payload: map[string]any{"v": 1}, IdempotencyKey: events.IKVersion(id, 1)})
		return nil // the fake transaction runs no SQL: only the staging rules of the unit are under test
	})
	if emitErr != nil {
		t.Fatalf("an event of a version without a team must be accepted: %v", emitErr)
	}
}

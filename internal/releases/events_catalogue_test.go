package releases_test

import (
	"context"
	"strings"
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

// Evidence for the OPEN item of the PR: the generated catalogue orders every release.* event per team (ordering "T"), and the platform refuses an
// event of that type without Scope.TeamID. A workspace or project version has no team, so it cannot be staged until the catalogue names another
// ordering scope for these events (for example "E", the entity). This test pins the fact; it fails when the catalogue changes, which is the cue
// to stage the events of every scope (see releases.Versions.stage).
func TestCatalogueOrdersReleaseEventsByTeam(t *testing.T) {
	for _, typ := range []string{"release.created", "release.updated", "release.state_changed", "release.released", "release.deleted"} {
		if c, ok := cat(typ); !ok || c.Ordering != "T" {
			t.Fatalf("%s: ordering %q (found %v), the staging rule of Versions.stage assumes T", typ, c.Ordering, ok)
		}
	}
	ws := uuid.New()
	actor := reqctx.Actor{WorkspaceID: ws, UserID: uuid.New(), MemberType: "internal", ActorType: "user"}
	ctx := events.WithDeps(reqctx.WithActor(context.Background(), actor), events.Deps{Catalogue: cat})
	err := (&testkit.DB{As: actor}).WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		id := uuid.New()
		return releases.UnitEventsForTest().Emit(ctx, tx, events.Event{Type: "release.created", Entity: events.EntityRef{Type: "release", ID: id},
			Payload: map[string]any{"v": 1}, IdempotencyKey: events.IKVersion(id, 1), Audit: &events.AuditRow{Level: "log"}})
	})
	if err == nil || !strings.Contains(err.Error(), "ordering scope") {
		t.Fatalf("an event without a team must be refused by the ordering rule: %v", err)
	}
}

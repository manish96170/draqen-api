//go:build dbtest && eventcat

package eventqueue_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// The real catalogue's system.outbox_lag_alert is alarm-only (no topic): the alert row is persisted and the relay marks it without publishing.
func TestF46RealCatalogueAlertIsPersisted(t *testing.T) {
	e := startPG(t)
	seed(t, e.admin, uuid.New(), 1, 1, "events-rules")
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET created_at = now() - interval '30 minutes'"); err != nil {
		t.Fatal(err)
	}
	ctx := events.WithDeps(context.Background(), events.Deps{Catalogue: events.EventcatCatalogue()})
	r := newRelay(t, e, &recPub{}, &metrics{})
	if _, err := r.Health(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE type = $1 AND workspace_id IS NULL", events.LagAlertType) != 1 {
		t.Fatal("alert row not persisted")
	}
}

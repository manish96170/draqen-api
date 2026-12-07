//go:build dbtest && eventcat

package queue_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/adapters"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// The SQS DLQ recorder writes system.dlq_message_received (real generated catalogue) on the tenant stream, at-least-once with a stable key
// per message; a system message, a malformed body and a workspace that does not exist write nothing.
func TestDeadRecorderWritesTheEvent(t *testing.T) {
	admin, app, sys := startPG(t)
	events.Configure(events.Deps{Catalogue: events.EventcatCatalogue()})
	ws, forged := uuid.New(), uuid.New()
	rs := &testkit.WorkspaceResolver{}
	rs.Add(identity.Workspace{ID: ws, Slug: "a", Status: "active"})
	rec, err := adapters.DeadRecorder(openDB(t, app, sys), nil, rs)
	if err != nil {
		t.Fatal(err)
	}
	mk := func(w uuid.UUID, id, kind string) queue.Delivery {
		return queue.Delivery{Message: queue.Message{Queue: "jobs-bulk", Kind: kind, WorkspaceID: w}, ID: id, Attempt: 5}
	}
	ctx := context.Background()
	for _, m := range []queue.Delivery{mk(ws, "sqs-1", "k"), mk(ws, "sqs-1", "k"), mk(ws, "sqs-2", "k"), mk(uuid.Nil, "sqs-3", "k")} {
		if err := rec(ctx, m, queue.ErrBadMessage); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []queue.Delivery{mk(forged, "sqs-4", "k"), mk(ws, "sqs-5", "")} {
		if err := rec(ctx, m, nil); err == nil {
			t.Fatalf("%v must not be recorded", m.ID)
		}
	}
	var n, keys int
	if err := admin.QueryRow(ctx, `SELECT count(*), count(DISTINCT idempotency_key) FROM outbox WHERE type = $1 AND workspace_id = $2`, adapters.DeadEventType, ws).Scan(&n, &keys); err != nil || n != 3 || keys != 2 {
		t.Fatalf("%d events, %d keys, %v", n, keys, err)
	}
	var class string
	if err := admin.QueryRow(ctx, `SELECT envelope->'payload'->>'error' FROM outbox WHERE type = $1 LIMIT 1`, adapters.DeadEventType).Scan(&class); err != nil || class != "bad_message" {
		t.Fatalf("error class %q %v", class, err)
	}
	if outboxCount(t, admin, adapters.DeadEventType) != 3 {
		t.Fatal("a system message, a malformed body or a forged workspace was recorded")
	}
}

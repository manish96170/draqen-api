//go:build dbtest

package queue_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/adapters"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// The SQS DLQ recorder writes system.dlq_message_received on the tenant stream, at-least-once with a stable key per message, and a system message writes nothing.
func TestDeadRecorderWritesTheEvent(t *testing.T) {
	admin, app, sys := startPG(t)
	rec := adapters.DeadRecorder(openDB(t, app, sys), nil)
	ws := uuid.New()
	d := queue.Delivery{Message: queue.Message{Queue: "jobs-bulk", WorkspaceID: ws}, ID: "sqs-1", Attempt: 5}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := rec(ctx, d, queue.ErrBadMessage); err != nil {
			t.Fatal(err)
		}
	}
	d.ID = "sqs-2"
	if err := rec(ctx, d, nil); err != nil {
		t.Fatal(err)
	}
	if err := rec(ctx, queue.Delivery{Message: queue.Message{Queue: "jobs-bulk"}, ID: "sqs-3"}, nil); err != nil {
		t.Fatal(err)
	}
	var n, keys int
	var q string
	var attempts int
	if err := admin.QueryRow(ctx, `SELECT count(*), count(DISTINCT idempotency_key) FROM outbox WHERE type = $1 AND workspace_id = $2`, adapters.DeadEventType, ws).Scan(&n, &keys); err != nil || n != 3 || keys != 2 {
		t.Fatalf("%d events, %d keys, %v", n, keys, err)
	}
	if err := admin.QueryRow(ctx, `SELECT envelope->'payload'->>'queue', (envelope->'payload'->>'attempts')::int FROM outbox WHERE type = $1 AND idempotency_key LIKE '%sqs-1' LIMIT 1`,
		adapters.DeadEventType).Scan(&q, &attempts); err != nil || q != "jobs-bulk" || attempts != 5 {
		t.Fatalf("payload %q %d %v", q, attempts, err)
	}
	if outboxCount(t, admin, adapters.DeadEventType) != 3 {
		t.Fatal("a system message must not be recorded")
	}
}

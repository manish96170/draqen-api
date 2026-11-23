package events

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const stub = "events: not implemented (F00-U13)"

// Register adds a consumer; worker boot loads all registered consumers for the queues it serves.
func Register(c Consumer) { panic(stub) }

// Inbox claims (consumer, eventID) in consumer_inbox; first is false when already claimed.
func Inbox(ctx context.Context, tx db.Tx, consumer string, eventID uuid.UUID) (first bool, err error) {
	panic(stub)
}

package events

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// outbound is a row of the outbox that routes to the stream, as a catch-up reads it; a row that is not relayed exists but has not arrived (in flight or
// waiting for a resend).
type outbound struct {
	id      uuid.UUID
	created time.Time
	typ     string
	pos     Position
	relayed bool
}

// catchStore is the durable side of the catch-up: the state of a stream and the read of its outbox rows. The Postgres one is catchup_store_pg.go.
type catchStore interface {
	peek(ctx context.Context, k catchKey) (catchState, bool, error)
	start(ctx context.Context, k catchKey) error // creates the state of a stream that has none
	lease(ctx context.Context, k catchKey, token string, now time.Time, gated bool) (catchState, leaseResult, error)
	save(ctx context.Context, k catchKey, token string, now time.Time, st catchState) (bool, error)
	finish(ctx context.Context, k catchKey, token string, now time.Time, reruns int, end func(cur catchState, final bool) catchState) (again bool, err error)
	// due lists up to limit streams that have work: due, past their back-off, and with no live lease.
	due(ctx context.Context, now time.Time, limit int) ([]catchKey, error)
	// recheck reads the rows at exactly these positions (relayed or not): the abandoned ones.
	recheck(ctx context.Context, k catchKey, ps []Position) ([]outbound, error)
	// page reads up to limit rows of the stream above from, in position order: all of them, relayed or not, however old.
	page(ctx context.Context, k catchKey, from Position, limit int) ([]outbound, error)
}

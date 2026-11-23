package outbox

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// ErrUnsupportedSpelling: the legacy forms Write(tx, "type", payload) and untyped values cannot carry entity and idempotency key.
var ErrUnsupportedSpelling = errors.New("outbox: spelling carries no entity or idempotency key, use events.Event")

// Emit stages ev on the Unit of tx (F10, F13, F14, F16 spelling: outbox.Emit(ctx, tx, ev)).
func Emit(ctx context.Context, tx db.Tx, ev events.Event) error { return events.From(tx).Emit(ctx, ev) }

// Append is Emit under the F04 spelling.
func Append(ctx context.Context, tx db.Tx, ev events.Event) error { return Emit(ctx, tx, ev) }

// EmitAll stages the events in order and stops at the first error (F21 spelling).
func EmitAll(ctx context.Context, tx db.Tx, evs []events.Event) error {
	for _, ev := range evs {
		if err := Emit(ctx, tx, ev); err != nil {
			return err
		}
	}
	return nil
}

// Write is the ctx-less F09 and F15 spelling: it needs a Unit already begun on tx (its context is reused) and accepts events.Event,
// *events.Event or events.Envelope; an Envelope keeps no key of its own, so one is derived (entity id and version) when it has a version.
func Write(tx db.Tx, ev any, rest ...any) error {
	if len(rest) > 0 {
		return ErrUnsupportedSpelling
	}
	var e events.Event
	switch v := ev.(type) {
	case events.Event:
		e = v
	case *events.Event:
		if v == nil {
			return ErrUnsupportedSpelling
		}
		e = *v
	case events.Envelope:
		e = events.Event{Type: v.Type, Entity: v.Entity, OccurredAt: v.OccurredAt}
		e.Payload = v.Payload
		if v.Entity.Version != nil {
			e.IdempotencyKey = events.IKVersion(v.Entity.ID, *v.Entity.Version)
		}
	default:
		return ErrUnsupportedSpelling
	}
	return events.From(tx).EmitCompat(e)
}

package fields

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// PgBumper is the Bumper over config.Bump(fields): the cached effective configs are stale from the commit of the change.
type PgBumper struct{}

func (PgBumper) Bump(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
	return config.Bump(ctx, tx, ws, "fields")
}

// PgEmitter is the Emitter over the events unit of the transaction.
type PgEmitter struct{}

func (PgEmitter) Emit(ctx context.Context, tx db.Tx, ev events.Event) error {
	return events.From(tx).Emit(ctx, ev)
}

var (
	_ Bumper  = PgBumper{}
	_ Emitter = PgEmitter{}
)

package teamtypes

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

// PgEmitter is the Emitter over the events unit of the transaction.
type PgEmitter struct{}

func (PgEmitter) Emit(ctx context.Context, tx db.Tx, ev events.Event) error {
	return events.From(tx).Emit(ctx, ev)
}

// PgBumper is the Bumper over config.Bump.
type PgBumper struct{}

func (PgBumper) Bump(ctx context.Context, tx db.Tx, ws uuid.UUID) (int64, error) {
	if err := config.Bump(ctx, tx, ws, "workflow"); err != nil {
		return 0, err
	}
	return engine.PgRepo{}.Workflow(ctx, tx, ws)
}

// PgRebinds is the Rebinds port over the rebind package.
type PgRebinds struct {
	rebind.PgBatches
	rebind.PgEnqueuer
}

var (
	_ Emitter = PgEmitter{}
	_ Bumper  = PgBumper{}
	_ Rebinds = PgRebinds{}
)

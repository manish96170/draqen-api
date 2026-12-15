package publish

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// ApplyWith runs Apply with any emitter (the production path passes the *events.Unit of the transaction).
func (d *Domain) ApplyWith(ctx context.Context, tx db.Tx, u events.Emitter, ws uuid.UUID, s config.Subject, raw json.RawMessage) (config.Applied, error) {
	return d.apply(ctx, tx, u, ws, s, raw)
}

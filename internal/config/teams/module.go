package teams

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// UnitEvents stages events on the Unit of the transaction (events.From); the pre-commit hook of the transaction seals it.
type UnitEvents struct{}

func (UnitEvents) Emit(ctx context.Context, tx db.Tx, ev events.Event) error {
	return events.From(tx).Emit(ctx, ev)
}

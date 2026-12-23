package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

func emitNote(ctx context.Context, tx db.Tx, typ, action string, n NoteRow, write uuid.UUID, mentions []uuid.UUID) error {
	return events.From(tx).Emit(ctx, EventNote(typ, action, n, write, mentions))
}

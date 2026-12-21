package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// DeleteNote is deleteNote: a soft delete (the row is purged after 30 days by retention), which also unpins. The same grant as an edit (own_only: only
// the author's notes). A deleted or missing note is 404.
func (s *Service) DeleteNote(ctx context.Context, actor reqctx.Actor, in NoteRef) error {
	return s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		c, n, err := s.lockedNote(ctx, tx, actor, ws, in.Ref, &in.NoteID)
		if err != nil {
			return err
		}
		gone, err := s.store.NoteDelete(ctx, tx, ws, c.ID, n.ID)
		if err != nil {
			return err
		}
		return emitNote(ctx, tx, evNoteDeleted, "remove", gone, s.newID(), nil)
	})
}

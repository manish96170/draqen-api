package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// CreateNote is createNote (RULE-71): an internal rich-text note, authored by the actor, optionally pinned (at most five pinned per customer; the
// customer row lock serializes the creators and pinners of one customer). A mention of a user who is not an active internal member is 422.
func (s *Service) CreateNote(ctx context.Context, actor reqctx.Actor, in NoteCreate) (out Note, err error) {
	body, err := normalizeNote(in.Body)
	if err != nil {
		return out, err
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		c, err := s.lockedNoteCustomer(ctx, tx, actor, ws, in.Ref)
		if err != nil {
			return err
		}
		if err = s.canManageNote(ctx, actor, c.ID, actor.UserID); err != nil {
			return err
		}
		if err = s.checkMentions(ctx, tx, ws, body.mentions); err != nil {
			return err
		}
		if in.Pinned {
			if err = s.pinRoom(ctx, tx, ws, c.ID); err != nil {
				return err
			}
		}
		n, err := s.store.NoteInsert(ctx, tx, NoteRow{ID: s.newID(), WorkspaceID: ws, CustomerID: c.ID, AuthorID: actor.UserID, BodyJSON: body.json, BodyText: body.text, IsPinned: in.Pinned})
		if err != nil {
			return err
		}
		out = noteView(n)
		return emitNote(ctx, tx, evNoteAdded, "create", n, n.CreatedAt.UnixMicro(), body.mentions)
	})
	return out, err
}

package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// UpdateNote is updateNote: the body and the pin. It needs customer.note.manage; with the own_only grant only the author's notes (403 otherwise).
// A deleted or missing note is 404. Unpinned to pinned needs room (RULE-71); edited_at is stamped when the body changes.
func (s *Service) UpdateNote(ctx context.Context, actor reqctx.Actor, in NoteUpdate) (out Note, err error) {
	var body *noteBody
	if in.Body != nil {
		b, err := normalizeNote(in.Body)
		if err != nil {
			return out, err
		}
		body = &b
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		c, err := s.lockedNoteCustomer(ctx, tx, actor, ws, in.Ref)
		if err != nil {
			return err
		}
		n, err := s.store.NoteGet(ctx, tx, ws, c.ID, in.NoteID, true)
		if err != nil {
			return err
		}
		if err = s.canManageNote(ctx, actor, c.ID, n.AuthorID); err != nil {
			return err
		}
		edited := body != nil && (n.BodyText != body.text || !sameJSON(n.BodyJSON, body.json))
		if body != nil {
			if err = s.checkMentions(ctx, tx, ws, body.mentions); err != nil {
				return err
			}
			n.BodyJSON, n.BodyText = body.json, body.text
		}
		pinChanged := in.Pinned != nil && *in.Pinned != n.IsPinned
		if pinChanged {
			if *in.Pinned {
				if err = s.pinRoom(ctx, tx, ws, c.ID); err != nil {
					return err
				}
			}
			n.IsPinned = *in.Pinned
		}
		if !edited && !pinChanged {
			out = noteView(n)
			return nil
		}
		saved, err := s.store.NoteSave(ctx, tx, n, edited)
		if err != nil {
			return err
		}
		out = noteView(saved)
		return emitNote(ctx, tx, evNoteUpdated, "update", saved, saved.UpdatedAt.UnixMicro(), nil)
	})
	return out, err
}

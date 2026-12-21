package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// decideNote is the decision of a note write, in this order and without any lock: (1) some customer.note.manage grant at all (else 403 before any
// row is read); (2) the customer named by ref exists and is readable (the identical 404 for missing, deleted and out of scope); (3) note.manage on that
// customer, for a note write with its author (own_only), else 403; (4) the note, when named, exists on the customer (404). A refused actor never waits.
func (s *Service) decideNote(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, ref string, note *uuid.UUID) (Customer, *NoteRow, error) {
	if err := s.mayManageNotes(ctx, actor); err != nil {
		return Customer{}, nil, err
	}
	row, err := s.store.Lookup(ctx, tx, ws, ref)
	if err != nil {
		return row, nil, err
	}
	c, err := s.store.Get(ctx, tx, s.vis, actor, row.ID.String())
	if err != nil {
		return c, nil, err
	}
	author := actor.UserID
	var n *NoteRow
	if note != nil {
		got, err := s.store.NoteGet(ctx, tx, ws, c.ID, *note, false)
		if err != nil {
			return c, nil, err
		}
		n, author = &got, got.AuthorID
	}
	return c, n, s.canManageNote(ctx, actor, c.ID, author)
}

// lockedNote decides on a non-locking read, takes the customer row lock (it serializes the pinners of one customer), decides again with the REQUESTED
// reference on the locked row (a slug that moved is the 404 of a missing customer) and, for a named note, locks and re-checks the note.
func (s *Service) lockedNote(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, ref string, note *uuid.UUID) (Customer, NoteRow, error) {
	seen, _, err := s.decideNote(ctx, tx, actor, ws, ref, note)
	if err != nil {
		return seen, NoteRow{}, err
	}
	if s.afterRead != nil {
		s.afterRead()
	}
	locked, err := s.store.GetForUpdate(ctx, tx, ws, seen.ID.String())
	if err != nil {
		return locked, NoteRow{}, err
	}
	again, _, err := s.decideNote(ctx, tx, actor, ws, ref, note)
	if err != nil {
		return again, NoteRow{}, err
	}
	if again.ID != locked.ID {
		return locked, NoteRow{}, NotFound()
	}
	if locked.MergedInto != nil {
		return locked, NoteRow{}, Merged()
	}
	if note == nil {
		return locked, NoteRow{}, nil
	}
	n, err := s.store.NoteGet(ctx, tx, ws, locked.ID, *note, true)
	if err != nil {
		return locked, n, err
	}
	return locked, n, s.canManageNote(ctx, actor, locked.ID, n.AuthorID)
}

// canManageNote is the grant on one note: customer.note.manage on the customer. The note's author is both the creator and the only assignee: own_only is
// decided (yes for the author, no for everyone else) instead of unknown, which a deny cell would treat as a match and refuse foreign notes too.
func (s *Service) canManageNote(ctx context.Context, actor reqctx.Actor, customer, author uuid.UUID) error {
	d, err := s.authz.Can(ctx, actor, AtomNoteManage, authz.Scope{CustomerID: customer, Attrs: authz.Attrs{CreatorID: author, AssigneeIDs: []uuid.UUID{author}}})
	if err != nil {
		return err
	}
	if !d.Allow {
		return forbidden()
	}
	return nil
}

// pinRoom is RULE-71: a note may become pinned only while fewer than five are. The caller holds the customer lock, so two pinners cannot both pass.
func (s *Service) pinRoom(ctx context.Context, tx db.Tx, ws, customer uuid.UUID) error {
	n, err := s.store.PinnedCount(ctx, tx, ws, customer)
	if err != nil {
		return err
	}
	if n >= MaxPinnedNotes {
		return PinnedLimit()
	}
	return nil
}

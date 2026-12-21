package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// authorizeNoteWrite is the decision of a note write on the customer named by ref: the actor needs some customer.note.manage grant (else 403 before any
// row is read), the customer must be readable (the identical 404 for missing, deleted and out of scope; 403 without customer.read). It takes no lock.
func (s *Service) authorizeNoteWrite(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, ref string) (Customer, error) {
	if err := s.mayAny(ctx, actor, AtomNoteManage); err != nil {
		return Customer{}, err
	}
	row, err := s.store.Lookup(ctx, tx, ws, ref)
	if err != nil {
		return row, err
	}
	return s.store.Get(ctx, tx, s.vis, actor, row.ID.String())
}

// lockedNoteCustomer authorizes, takes the customer row lock (it serializes the pinners of one customer) and decides again on the locked row.
func (s *Service) lockedNoteCustomer(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, ref string) (Customer, error) {
	seen, err := s.authorizeNoteWrite(ctx, tx, actor, ws, ref)
	if err != nil {
		return seen, err
	}
	if s.afterRead != nil {
		s.afterRead()
	}
	locked, err := s.store.GetForUpdate(ctx, tx, ws, seen.ID.String())
	if err != nil {
		return locked, err
	}
	again, err := s.authorizeNoteWrite(ctx, tx, actor, ws, seen.ID.String())
	if err != nil {
		return again, err
	}
	if again.ID != locked.ID {
		return locked, NotFound()
	}
	if locked.MergedInto != nil {
		return locked, Merged()
	}
	return locked, nil
}

// canManageNote is the grant on one note: customer.note.manage on the customer with the note's author as creator, so own_only matches the author only.
func (s *Service) canManageNote(ctx context.Context, actor reqctx.Actor, customer, author uuid.UUID) error {
	d, err := s.authz.Can(ctx, actor, AtomNoteManage, authz.Scope{CustomerID: customer, Attrs: authz.Attrs{CreatorID: author}})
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

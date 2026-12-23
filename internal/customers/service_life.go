package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var archivedFields = []string{"archived_at", "status"}

// RequireAcceptsNew is the guard of RULE-4 for later units (contacts, requests): call it in the write transaction before adding a contact or a request to
// the customer. It reads the row FOR SHARE, so a concurrent archive (FOR UPDATE) is serialized with the add: 409 customer_archived for an archived
// customer, 409 customer_merged for a merged-away one, the plain not-found for a missing or deleted one.
func (s *Service) RequireAcceptsNew(ctx context.Context, q db.Querier, ws, customer uuid.UUID) error {
	c, err := s.store.LockShare(ctx, q, ws, customer)
	if err != nil {
		return err
	}
	switch {
	case c.ArchivedAt != nil || c.Status == StatusArchived:
		return Archived()
	case c.MergedInto != nil:
		return Merged()
	}
	return nil
}

// Archive is archiveCustomer: customer.edit on the customer. status becomes archived (RULE-4: only here); members and tickets stay. An archived customer
// answers its current view without a write or an event.
func (s *Service) Archive(ctx context.Context, actor reqctx.Actor, in LifeInput) (View, error) {
	return s.life(ctx, actor, in.Ref, LifeArchive)
}

// Restore is restoreCustomer: customer.edit. status returns to active and archived_at to null. The customer counts again toward customers.max, so the
// limit is checked under the creators' lock (402 entitlement_required).
func (s *Service) Restore(ctx context.Context, actor reqctx.Actor, in LifeInput) (View, error) {
	return s.life(ctx, actor, in.Ref, LifeRestore)
}

func (s *Service) life(ctx context.Context, actor reqctx.Actor, ref string, op LifeOp) (out View, err error) {
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if ref == "" || len(ref) > 255 {
		return out, fieldErr("customer_id", "invalid", "A uuid or a slug.")
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		out, err = s.lifeTx(ctx, tx, actor, ws, ref, op)
		return err
	})
	return out, err
}

func (s *Service) lifeTx(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, ref string, op LifeOp) (View, error) {
	if err := s.mayEditAny(ctx, actor); err != nil {
		return View{}, err
	}
	seen, err := s.authorize(ctx, tx, actor, ws, ref)
	if err != nil {
		return View{}, err
	}
	if s.afterRead != nil {
		s.afterRead()
	}
	if op == LifeRestore {
		if err = s.store.LockCreate(ctx, tx, ws); err != nil {
			return View{}, err
		}
	}
	old, err := s.store.GetForUpdate(ctx, tx, ws, seen.ID.String())
	if err != nil {
		return View{}, err
	}
	again, err := s.authorize(ctx, tx, actor, ws, ref)
	if err != nil {
		return View{}, err
	}
	if again.ID != old.ID {
		return View{}, NotFound()
	}
	archived := old.ArchivedAt != nil || old.Status == StatusArchived
	if old.MergedInto != nil || archived == (op == LifeArchive) {
		if old.MergedInto != nil {
			return View{}, Merged()
		}
		return s.respond(ctx, tx, actor, old)
	}
	if op == LifeRestore {
		if err = s.restoreRoom(ctx, tx, ws); err != nil {
			return View{}, err
		}
	}
	out, err := s.store.Life(ctx, tx, old, op)
	if err != nil {
		return View{}, err
	}
	if err = s.withDomain(ctx, tx, &out); err != nil {
		return View{}, err
	}
	v, err := s.respond(ctx, tx, actor, out)
	if err != nil {
		return View{}, err
	}
	return v, emitAll(ctx, tx, []events.Event{EventCustomerUpdated(out, archivedFields)})
}

func (s *Service) restoreRoom(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
	n, err := s.store.CountCounted(ctx, tx, ws)
	if err != nil {
		return err
	}
	return s.ent.CheckLimit(ctx, ws, LimitKey, n, 1)
}

// Delete is deleteCustomer (RULE-5): customer.delete on the customer, soft delete (deleted_at; the 30-day purge job is another unit). The scope and read
// decisions come first, on a non-locking read and again on the locked row, so a refused actor learns nothing from confirm_name or the members. Then:
// 409 has_active_members while a contact is active or invited, 422 confirm_name when it is not the exact name. Tickets keep customer_id.
func (s *Service) Delete(ctx context.Context, actor reqctx.Actor, in DeleteInput) error {
	if err := staffOnly(actor); err != nil {
		return err
	}
	if in.Ref == "" || len(in.Ref) > 255 {
		return fieldErr("customer_id", "invalid", "A uuid or a slug.")
	}
	return s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		if err := s.mayDeleteAny(ctx, actor); err != nil {
			return err
		}
		seen, err := s.authorizeWith(ctx, tx, actor, ws, in.Ref, s.requireDelete)
		if err != nil {
			return err
		}
		if s.afterRead != nil {
			s.afterRead()
		}
		old, err := s.store.GetForUpdate(ctx, tx, ws, seen.ID.String())
		if err != nil {
			return err
		}
		again, err := s.authorizeWith(ctx, tx, actor, ws, in.Ref, s.requireDelete)
		if err != nil {
			return err
		}
		if again.ID != old.ID {
			return NotFound()
		}
		if in.ConfirmName != old.Name {
			return ConfirmNameMismatch()
		}
		if has, err := s.store.ActiveMembers(ctx, tx, ws, old.ID); err != nil || has {
			if err == nil {
				err = ActiveMembers()
			}
			return err
		}
		out, err := s.store.Life(ctx, tx, old, LifeDelete)
		if err != nil {
			return err
		}
		return emitAll(ctx, tx, []events.Event{EventCustomerDeleted(out)})
	})
}

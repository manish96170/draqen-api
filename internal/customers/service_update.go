package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Update is updateCustomer (RULE-1 to RULE-4, RULE-7, RULE-8). It needs customer.edit on the customer; the fields arr_cents, currency and contract_*
// also need customer.financial.edit. expected_version is optional (RULE-7, contract): when sent it must match, else 409 with the current customer,
// projected exactly as getCustomer would for this actor, or a plain 409 when the actor may not read it. The row is locked FOR UPDATE, so two
// updaters with one version are serialized and exactly one wins.
func (s *Service) Update(ctx context.Context, actor reqctx.Actor, in UpdateInput) (out View, err error) {
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	in, err = ValidateUpdate(in)
	if err != nil {
		return out, err
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		out, err = s.update(ctx, tx, actor, ws, in)
		return err
	})
	return out, err
}

func (s *Service) update(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, in UpdateInput) (View, error) {
	if err := s.mayEditAny(ctx, actor); err != nil {
		return View{}, err
	}
	seen, err := s.authorize(ctx, tx, actor, ws, in.Ref)
	if err != nil {
		return View{}, err
	}
	if s.afterRead != nil {
		s.afterRead()
	}
	if err = s.lockFXShared(ctx, tx, ws, in.ARRCents.Set || in.Currency.Set); err != nil { // lock order step 0
		return View{}, err
	}
	if err = s.lockTier(ctx, tx, ws, in.Tier); err != nil {
		return View{}, err
	}
	if in.Name != nil || in.Slug != nil {
		if err = s.store.LockCreate(ctx, tx, ws); err != nil {
			return View{}, err
		}
	}
	old, err := s.store.GetForUpdate(ctx, tx, ws, seen.ID.String())
	if err != nil {
		return View{}, err
	}
	// The decision is taken again on the locked row: a row deleted, or a slug handed to another customer, since the first read is the same 404.
	again, err := s.authorize(ctx, tx, actor, ws, in.Ref)
	if err != nil {
		return View{}, err
	}
	if again.ID != old.ID {
		return View{}, NotFound()
	}
	if err = s.requireFinancialEdit(ctx, actor, old.ID, financialPatchPaths(in)); err != nil {
		return View{}, err
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion != old.Version {
		return View{}, s.conflict(ctx, tx, actor, old.ID.String())
	}
	return s.apply(ctx, tx, actor, old, in)
}

// conflict is the 409 of a stale expected_version. It carries the current customer only when the actor may read it, by the SAME function as
// getCustomer (readView): a denied or invisible read (typed 403/404 only; every other error propagates) gives a plain conflict, so the 409 never discloses a customer GET would refuse.
func (s *Service) conflict(ctx context.Context, tx db.Tx, actor reqctx.Actor, ref string) error {
	v, err := s.readView(ctx, tx, actor, ref)
	var ae *apperr.Error
	if errors.As(err, &ae) && (ae.Code == apperr.CodeForbidden || ae.Code == apperr.CodeNotFound) {
		return VersionConflict(nil)
	}
	if err != nil {
		return err
	}
	return VersionConflict(v)
}

// authorize is the decision of an edit on the customer named by ref, in this order: (1) the row exists and is in the actor's edit scope, else the one
// not-found error for every actor; (2) the actor may GET it (composed read), else 403 or the same 404. It takes no lock, so a row the actor cannot
// edit never makes it wait. The caller without any customer.edit grant was refused before (mayEditAny), independent of existence.
func (s *Service) authorize(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, ref string) (Customer, error) {
	return s.authorizeWith(ctx, tx, actor, ws, ref, s.requireEdit)
}

func (s *Service) authorizeWith(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, ref string, require func(context.Context, reqctx.Actor, uuid.UUID) error) (Customer, error) {
	row, err := s.store.Lookup(ctx, tx, ws, ref)
	if err != nil {
		return row, err
	}
	if err = require(ctx, actor, row.ID); err != nil {
		return row, err
	}
	return s.store.Get(ctx, tx, s.vis, actor, row.ID.String())
}

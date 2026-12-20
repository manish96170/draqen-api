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
	// Visibility and edit scope are decided on a NON-locking read: a row the actor cannot see or edit (or that does not exist) never takes or waits for
	// a lock, so timing tells nothing; an actor GET would refuse is refused (403) before anything is written.
	seen, err := s.store.Get(ctx, tx, s.vis, actor, in.Ref)
	if err != nil {
		return View{}, err
	}
	if err = s.requireEdit(ctx, actor, seen.ID); err != nil {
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

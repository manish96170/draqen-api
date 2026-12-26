package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Each authorization check names its atoms as constants (authzlint atom-const). The customer.* atoms accept the scope workspace or customer
// (F14 6.2): a check on a row passes the row's customer id, a check without a row passes the empty scope (a workspace grant).

func rowScope(id uuid.UUID) authz.Scope { return authz.Scope{CustomerID: id} }

// canFinancialRead is the financial-view decision for one row: customer.financial.read on that customer. The list asks the workspace form once
// (canFinancialAll) and falls back to this per row, so a customer-scoped grant strips every other row.
func (s *Service) canFinancialRead(ctx context.Context, actor reqctx.Actor, id uuid.UUID) (bool, error) {
	d, err := s.authz.Can(ctx, actor, AtomFinancialRead, rowScope(id))
	return d.Allow, err
}

// canFinancialAll is the workspace-wide financial read: needed to ORDER or FILTER by a financial field (RULE-3), which a customer-scoped grant
// cannot do because the order would reveal the value of rows the actor cannot see.
//
// "All" means a PROVABLY unrestricted plan (Plan.Trivial: exactly one unconditional workspace allow, no deny group, no intersection). Can with an empty scope is not
// enough: a workspace financial allow passes it although a customer-specific deny exists, which made the list project that customer's financial fields without a
// per-row check and allowed financial ordering (fixed in review round 5; the list falls back to the per-row decision when this is false).
func (s *Service) canFinancialAll(ctx context.Context, actor reqctx.Actor) (bool, error) {
	return s.unrestricted(ctx, actor, AtomFinancialRead)
}

// mayEditAny and mayDeleteAny are the cheap deny of a write: an actor whose plan for the atom is deny-all gets 403 before any row is read, so the 404 of
// a missing id never tells a no-grant actor which ids exist.
func (s *Service) mayEditAny(ctx context.Context, actor reqctx.Actor) error {
	p, err := s.authz.Plan(ctx, actor, AtomEdit)
	return denyAll(p, err)
}

func (s *Service) mayDeleteAny(ctx context.Context, actor reqctx.Actor) error {
	p, err := s.authz.Plan(ctx, actor, AtomDelete)
	return denyAll(p, err)
}

func denyAll(p authz.Plan, err error) error {
	if err != nil {
		return err
	}
	if _, deny := p.Trivial(); deny {
		return forbidden()
	}
	return nil
}

// notFoundUnless hides (404) a customer the actor holds no grant on: it cannot tell another customer from a missing one.
func notFoundUnless(d authz.Decision, err error) error {
	if err != nil {
		return err
	}
	if !d.Allow {
		return NotFound() // the SAME error value as a missing row (repo), so the two cannot be told apart
	}
	return nil
}

func (s *Service) requireEdit(ctx context.Context, actor reqctx.Actor, id uuid.UUID) error {
	d, err := s.authz.Can(ctx, actor, AtomEdit, rowScope(id))
	return notFoundUnless(d, err)
}

func (s *Service) requireDelete(ctx context.Context, actor reqctx.Actor, id uuid.UUID) error {
	d, err := s.authz.Can(ctx, actor, AtomDelete, rowScope(id))
	return notFoundUnless(d, err)
}

// requireFinancialEdit is RULE-3: writing arr_cents, currency or contract_* needs customer.financial.edit (403 with the field paths).
func (s *Service) requireFinancialEdit(ctx context.Context, actor reqctx.Actor, id uuid.UUID, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	d, err := s.authz.Can(ctx, actor, AtomFinancialEdit, rowScope(id))
	if err != nil {
		return err
	}
	if !d.Allow {
		return FinancialEditRequired(paths...)
	}
	return nil
}

// view is THE projection of a stored customer for an actor: getCustomer, every list row, the create and patch responses and the body of a 409
// all come through here, so the financial keys can never be present in one and absent in another.
func (s *Service) view(ctx context.Context, q db.Querier, actor reqctx.Actor, c Customer, fin *bool) (View, error) {
	ok := false
	if fin != nil {
		ok = *fin
	} else {
		var err error
		if ok, err = s.canFinancialRead(ctx, actor, c.ID); err != nil {
			return View{}, err
		}
	}
	base, err := s.baseCurrency(ctx, q, c.WorkspaceID)
	if err != nil {
		return View{}, err
	}
	return Project(c, ok, base), nil
}

// mayManageNotes is the cheap deny of a note write: no customer.note.manage grant at all is 403 before any row is read, so the 404 of a missing id
// never tells a no-grant actor which ids exist.
func (s *Service) mayManageNotes(ctx context.Context, actor reqctx.Actor) error {
	p, err := s.authz.Plan(ctx, actor, AtomNoteManage)
	if err != nil {
		return err
	}
	if _, deny := p.Trivial(); deny {
		return forbidden()
	}
	return nil
}

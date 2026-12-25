package customers

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// decideEdit is the decision of an edit on a request, uniform with the other request operations: a request outside the scope the actor can PROVE is the identical 404 of
// a missing one (no oracle for ids outside the scope); 403 is for a request inside it whose edit is refused. The scope is "the actor can read the customer's requests,
// or holds an edit grant that covers the customer". editInScope asks Can WITHOUT the creator attributes, so an OWN-ONLY edit grant cannot be proven from here: for a
// foreign request with no read grant it stays a 404 (the more private answer), never a 403.
func (s *Service) decideEdit(ctx context.Context, actor reqctx.Actor, r RequestRow) error {
	err := s.canEditRequest(ctx, actor, r)
	if err == nil {
		return nil
	}
	if ok, rerr := s.canReadRequest(ctx, actor, r.CustomerID); rerr != nil || ok {
		return err
	}
	if inScope, serr := s.editInScope(ctx, actor, r); serr != nil || inScope {
		return err
	}
	return RequestNotFound()
}

// editInScope: some customer_request.edit grant that needs no row attribute covers the customer.
func (s *Service) editInScope(ctx context.Context, actor reqctx.Actor, r RequestRow) (bool, error) {
	d, err := s.authz.Can(ctx, actor, AtomRequestEdit, rowScope(r.CustomerID))
	return d.Allow, err
}

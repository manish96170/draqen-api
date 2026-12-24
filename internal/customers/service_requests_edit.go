package customers

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// decideEdit is the decision of an edit on a request, uniform with the other request operations: a request the actor can neither read nor edit is the identical 404
// of a missing one (no oracle for ids outside the scope); 403 is for a request in the actor's scope (readable, or editable at all) whose edit is refused (own_only).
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

// editInScope: some customer_request.edit grant covers the customer (own_only ignored: the row's creator is not asked), so the request is not outside the scope.
func (s *Service) editInScope(ctx context.Context, actor reqctx.Actor, r RequestRow) (bool, error) {
	d, err := s.authz.Can(ctx, actor, AtomRequestEdit, rowScope(r.CustomerID))
	return d.Allow, err
}

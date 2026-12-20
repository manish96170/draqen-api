package customers

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// readView is THE read decision of getCustomer, used by Get and by the body of a 409 so the two can never differ: the row is read through the
// visibility composer (customer.read with its scopes; no grant is 403, an invisible row 404) and projected for the actor (financial keys only with
// customer.financial.read on that row). The x-permissions of getCustomer also name customer.org.read, the arm of a customer-type actor, which never
// reaches this service (staffOnly answers first).
func (s *Service) readView(ctx context.Context, q db.Querier, actor reqctx.Actor, ref string) (View, error) {
	c, err := s.store.Get(ctx, q, s.vis, actor, ref)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, q, actor, c, nil)
}

// Get is getCustomer: a customer by uuid or slug. A row the actor cannot see is 404 like a missing one, a merged-away row is returned with
// merged_into_customer_id (RULE-8). Without customer.financial.read the view has no arr, arr_base or contract_* key.
func (s *Service) Get(ctx context.Context, actor reqctx.Actor, q GetQuery) (out View, err error) {
	if _, err = wsOf(actor); err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if q.Ref == "" || len(q.Ref) > 255 {
		return out, fieldErr("customer_id", "invalid", "A uuid or a slug.")
	}
	ctx = reqctx.WithActor(ctx, actor)
	err = s.db.Read(ctx, func(ctx context.Context, tx db.Querier) error {
		out, err = s.readView(ctx, tx, actor, q.Ref)
		return err
	})
	return out, err
}

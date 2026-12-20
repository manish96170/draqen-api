package customers

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// respond is THE response of a write: the customer projected by the SAME read decision as getCustomer (readView: composer, scopes, financial
// stripping). Writers check that the actor may read BEFORE they mutate (mayRead, requireReadable), so a failure here only rolls the write back.
func (s *Service) respond(ctx context.Context, tx db.Querier, actor reqctx.Actor, c Customer) (View, error) {
	return s.readView(ctx, tx, actor, c.ID.String())
}

// mayRead is the workspace-wide customer.read check of a create: the response must be the full object GET would give, so an actor GET would refuse
// is refused (403) before anything is written.
func (s *Service) mayRead(ctx context.Context, actor reqctx.Actor) error {
	d, err := s.authz.Can(ctx, actor, AtomRead, authz.Scope{})
	if err != nil {
		return err
	}
	if !d.Allow {
		return forbidden()
	}
	return nil
}

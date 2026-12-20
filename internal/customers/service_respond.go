package customers

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// respond is THE response of a write: the customer projected by the SAME read decision as getCustomer (readView: composer, scopes, financial
// stripping). An actor that GET would refuse (no customer.read, or the row out of its scope) gets the acknowledgement {id, version} only, never a field.
func (s *Service) respond(ctx context.Context, tx db.Querier, actor reqctx.Actor, c Customer) (View, error) {
	v, err := s.readView(ctx, tx, actor, c.ID.String())
	var ae *apperr.Error
	if errors.As(err, &ae) && (ae.Code == apperr.CodeForbidden || ae.Code == apperr.CodeNotFound) {
		return Ack(c), nil
	}
	return v, err
}

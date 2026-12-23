package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// withDomains fills Domains of every customer of the slice with ONE grouped read (no N+1): the one helper of every emitter of a CustomerSnap
// (customer.created, customer.updated), called before the first emit (the reads come before audit.write, service_tier_lock.go).
func (s *Service) withDomains(ctx context.Context, q db.Querier, ws uuid.UUID, cs []Customer) error {
	ids := make([]uuid.UUID, len(cs))
	for i, c := range cs {
		ids[i] = c.ID
	}
	m, err := s.store.DomainsOf(ctx, q, ws, ids)
	if err != nil {
		return err
	}
	for i := range cs {
		cs[i].Domains = m[cs[i].ID]
	}
	return nil
}

// withDomain is withDomains for one customer. NOTE: a future domain writer must hold the customer row lock so the snapshot is not stale.
func (s *Service) withDomain(ctx context.Context, q db.Querier, c *Customer) error {
	cs := []Customer{*c}
	if err := s.withDomains(ctx, q, c.WorkspaceID, cs); err != nil {
		return err
	}
	*c = cs[0]
	return nil
}

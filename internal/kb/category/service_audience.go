// kb:authoring

package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// audienceOf is the emit-time audience (events.md R2): staff always; customers when the audience now or before was public or customers
// (the customers audience narrowed by the category scopes), so a customer that loses access still gets the invalidation. Conservative
// reading, OWNER item: the envelope's `public` flag has no field in events.Audience, so public categories list the customers explicitly.
func (s *Service) audienceOf(ctx context.Context, tx db.Tx, c kb.Category, old kb.Audience) (events.Audience, string, error) {
	aud, vis := events.Audience{Internal: true}, "internal"
	seen := map[uuid.UUID]bool{}
	for _, a := range []kb.Audience{c.Audience, old} {
		if a != kb.AudiencePublic && a != kb.AudienceCustomers {
			continue
		}
		vis = "customer"
		ids, err := s.store.CustomerIDs(ctx, tx, c.WorkspaceID, c.ID, a == kb.AudienceCustomers)
		if err != nil {
			return aud, vis, err
		}
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				aud.Customers = append(aud.Customers, id)
			}
		}
	}
	return aud, vis, nil
}

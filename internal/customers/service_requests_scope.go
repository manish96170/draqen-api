package customers

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// MaxListScan bounds the raw rows one list call reads when the read scope cannot be expressed as a customer id list.
const MaxListScan = 2000

// readScope turns the customer_request.read plan into a SQL scope: unrestricted (no filter), a list of customer ids (a customer-scoped grant, in SQL) or neither
// (a plan the service cannot express: the page loop then filters per row under the MaxListScan bound).
func (s *Service) readScope(ctx context.Context, actor reqctx.Actor) (ids []uuid.UUID, unrestricted, expressed bool, err error) {
	p, err := s.authz.Plan(ctx, actor, AtomRequestRead)
	if err != nil {
		return nil, false, false, err
	}
	if all, deny := p.Trivial(); deny {
		return []uuid.UUID{}, false, true, nil
	} else if all {
		return nil, true, true, nil
	}
	seen := map[int]bool{}
	for _, t := range p.Terms() {
		if t.Negated || seen[t.Group] && t.Kind != authz.TermAll {
			// a deny group, or a second term in one group: not a plain customer list
			if t.Negated || t.Col != authz.ColCustomer {
				return nil, false, false, nil
			}
		}
		seen[t.Group] = true
		switch {
		case t.Kind == authz.TermAll:
			return nil, true, true, nil
		case t.Kind == authz.TermIn && t.Col == authz.ColCustomer, t.Kind == authz.TermIs && t.Col == authz.ColCustomer:
			ids = append(ids, t.IDs...)
		default:
			return nil, false, false, nil
		}
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return slices.Compact(ids), false, true, nil
}

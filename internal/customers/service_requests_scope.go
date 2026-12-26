package customers

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// MaxListScan bounds the raw rows one list call reads.
const MaxListScan = 2000

// pageShape says whether the read plan of the actor can be paged safely. The authorizer (Can, per row) is the ONLY read decision: there is no SQL scope fast path (an
// unconditional allow, several customer terms of one group, deny groups and view-as intersections cannot be turned into a customer id list without re-implementing
// the authorizer). A plan that is exactly "one unconditional workspace-wide allow" (the plan's own Trivial answer) needs no per-row decision at all. A DENY-ALL plan
// has no readable row. Every other plan (customer-scoped grants, deny groups, intersections) is decided per row inside the bounded scan, and when the bound
// is reached before a page is full the call is refused with 422 scope_too_complex: a cursor would have to name a row the actor cannot read, and the signed (not
// encrypted) token would reveal its id.
func (s *Service) pageShape(ctx context.Context, actor reqctx.Actor) (trivial bool, err error) {
	p, err := s.authz.Plan(ctx, actor, AtomRequestRead)
	if err != nil {
		return false, err
	}
	all, _ := p.Trivial()
	return all, nil
}

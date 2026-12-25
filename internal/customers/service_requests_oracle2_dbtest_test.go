//go:build dbtest

package customers_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

// feed: the activity feed of every customer holds nothing a per-row decision denies:
func (e *oracleEnv) feed(t *testing.T, unrestricted bool) {
	q := e.q
	q.feed(t)
	for _, c := range []uuid.UUID{q.c1, q.c2, e.c3} {
		p, err := e.svc.Activity(q.ctx, e.actor, customers.ActivityQuery{Ref: c.String(), First: 50})
		if err != nil {
			continue // no customer.read on that customer: the feed is the 404
		}
		for _, n := range p.Nodes {
			raw := string(n.Data)
			if (n.Type == "customer_request.linked" || n.Type == "customer_request.unlinked") && e.denied[c] && raw != "{}" {
				t.Errorf("a link row of %s carries a payload to an actor the per-row decision denies: %s", e.names[c], raw)
			}
			if strings.Contains(raw, "demand_count") && !unrestricted {
				t.Errorf("the feed of %s carries demand_count to a restricted plan", e.names[c])
			}
			if strings.HasPrefix(n.Type, "customer_request.") && e.denied[c] && raw != "{}" {
				t.Errorf("the feed of %s carries a request payload the per-row decision denies: %s", e.names[c], raw)
			}
		}
	}
}

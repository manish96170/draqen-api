package visibility

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

func TestUnsetTermRendersAsNotKnown(t *testing.T) {
	for _, entity := range []Entity{"issue", "comment"} {
		spec, ok := DefaultRegistry().Get(entity)
		if !ok {
			t.Fatal(entity)
		}
		terms := []authz.Term{
			{Kind: authz.TermAll, Group: 1},
			{Kind: authz.TermIn, Col: authz.ColTeam, IDs: []uuid.UUID{tm0}, Group: 2, Negated: true},
			{Kind: authz.TermUnset, Col: authz.ColCustomer, Group: 2, Negated: true},
		}
		p, err := buildPred(terms, spec, uuid.Nil)
		if err != nil || len(p.deny) != 1 || len(p.deny[0]) != 2 {
			t.Fatalf("%s: %+v %v", entity, p, err)
		}
		s, _ := sqlb.Bind(predFrag(p, spec, "i", wsID, &sets{}), 1)
		if !strings.Contains(s, "NOT (") || !strings.Contains(s, "customer_id IS NOT NULL)") {
			t.Fatalf("%s: %s", entity, s)
		}
	}
	spec, _ := DefaultRegistry().Get("issue")
	for name, tm := range map[string]authz.Term{
		"other column": {Kind: authz.TermUnset, Col: authz.ColTeam},
		"with ids":     {Kind: authz.TermUnset, Col: authz.ColCustomer, IDs: []uuid.UUID{tm0}},
	} {
		if expressible(tm, spec) {
			t.Errorf("%s must not be expressible", name)
		}
	}
}

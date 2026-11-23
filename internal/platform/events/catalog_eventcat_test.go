//go:build eventcat

package events

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
)

// Real catalogue input: every generated event passes validation with a fully populated Event, so no OS, IK, visibility or audit code
// of events.merged.yaml is unknown to the unit.
func TestEveryCatalogueEventIsAcceptable(t *testing.T) {
	c := EventcatCatalogue()
	if eventcat.Count < 800 || len(eventcat.All) != eventcat.Count {
		t.Fatalf("catalogue count %d", eventcat.Count)
	}
	codes := map[string]int{}
	audit := 0
	for _, row := range eventcat.All {
		got, ok := c(row.Type)
		if !ok || got.Type != row.Type {
			t.Fatalf("lookup %s", row.Type)
		}
		codes["os:"+row.Ordering]++
		if row.Visibility != "internal" && row.Visibility != "customer" {
			t.Fatalf("%s: visibility %q", row.Type, row.Visibility)
		}
		r := &rec{}
		ctx := ctxFor(ws1, Deps{Catalogue: c})
		u := Begin(ctx, r, UnitOpts{})
		id := newID()
		e := evt(row.Type, id)
		e.Scope = Scope{TeamID: id, ProjectID: id, IssueID: id, CustomerID: id, UserID: id}
		if row.Audit {
			e.Audit = &AuditRow{}
			audit++
		}
		if err := u.Emit(ctx, e); err != nil {
			t.Fatalf("%s (OS %s, IK %s): %v", row.Type, row.Ordering, row.Idempotency, err)
		}
	}
	t.Logf("%d events, %d AU, ordering codes %v", eventcat.Count, audit, codes)
	if _, ok := c("issue.exploded"); ok {
		t.Fatal("unknown type found")
	}
}

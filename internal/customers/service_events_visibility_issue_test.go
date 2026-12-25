package customers

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
)

func TestIssueVisibilityEventMatchesTheCatalogue(t *testing.T) {
	cid, issue := uuid.New(), uuid.New()
	ev := EventIssueVisibilityChanged(IssueVisibility{IssueID: issue, CustomerID: cid, Visible: false, Previous: true, Cause: CauseHideLabel, Version: 4})
	sp := catalogueSpec(t, ev.Type)
	checkObject(t, ev.Type, payloadMap(t, ev.Payload), sp.Fields, nil, sp.Alt)
	cat, ok := eventcat.Lookup(ev.Type)
	if !ok || cat.Ordering != "I" || ev.Scope.IssueID != issue || ev.Visibility != "customer" || len(ev.InternalFields) != 2 {
		t.Fatalf("%+v %+v", cat, ev)
	}
	for _, c := range []string{CauseHideLabel, CauseCustomerFilter, CauseCustomerChanged} {
		if !slices.Contains([]string{"toggle", "hide_label", "customer_filter", "customer_changed", "type_default"}, c) {
			t.Errorf("cause %q is not in the catalogue", c)
		}
	}
}

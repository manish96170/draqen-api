package draft

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestExhaustedSortKeysAreRebalancedNotReported(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	long := strings.Repeat("V", 63)
	d := Doc{Statuses: []Status{{ID: a, SortKey: long + "1"}, {ID: b, SortKey: long + "2"}}}
	if _, err := keyAfter(d.Statuses[0].SortKey, d.Statuses[1].SortKey); err == nil {
		t.Fatal("fixture must be exhausted")
	}
	k, err := d.statusSlot(&a, uuid.Nil, false)
	if err != nil {
		t.Fatalf("exhaustion must not surface as an error: %v", err)
	}
	if k == "" || k <= d.Statuses[0].SortKey || k >= d.Statuses[1].SortKey {
		t.Fatalf("key %q is not between %q and %q", k, d.Statuses[0].SortKey, d.Statuses[1].SortKey)
	}
}

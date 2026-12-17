package category_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/category"
)

func TestPlanSortKey(t *testing.T) {
	sibs := []category.Sibling{{ID: nid(1), Key: "a"}, {ID: nid(2), Key: "b"}, {ID: nid(3), Key: "c"}}
	p := func(id byte) *uuid.UUID { u := nid(id); return &u }
	between := func(name string, before, after *uuid.UUID, lo, hi string) {
		k, err := category.PlanSortKey(sibs, before, after)
		if err != nil || !(lo == "" || k > lo) || !(hi == "" || k < hi) {
			t.Errorf("%s: key %q err %v, want (%q, %q)", name, k, err, lo, hi)
		}
	}
	between("last", nil, nil, "c", "")
	between("before first", p(1), nil, "", "a")
	between("before second", p(2), nil, "a", "b")
	between("after second", nil, p(2), "b", "c")
	between("after last", nil, p(3), "c", "")
	between("between", p(3), p(2), "b", "c")
	first, err := category.PlanSortKey(nil, nil, nil)
	if err != nil || first == "" {
		t.Fatalf("first key %q err %v", first, err)
	}
	for _, tc := range []struct {
		name          string
		before, after *uuid.UUID
	}{
		{"unknown before", p(9), nil}, {"unknown after", nil, p(9)}, {"wrong order", p(1), p(3)},
	} {
		if _, err := category.PlanSortKey(sibs, tc.before, tc.after); err == nil {
			t.Errorf("%s accepted", tc.name)
		}
	}
}

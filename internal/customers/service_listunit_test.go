package customers

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestOrdersAreServedByTheirIndexDirection(t *testing.T) {
	cases := map[[2]string]struct{ desc, idDesc, nullable, fin bool }{
		{"name", "asc"}:              {false, false, false, false},
		{"name", "desc"}:             {true, true, false, false},
		{"arr_base_cents", "desc"}:   {true, false, true, true},
		{"arr_base_cents", "asc"}:    {false, false, true, true},
		{"last_activity_at", "desc"}: {true, false, true, false},
		{"last_activity_at", "asc"}:  {false, false, true, false},
		{"open_issue_count", "desc"}: {true, false, false, false},
		{"open_issue_count", "asc"}:  {false, true, false, false},
		{"health_score", "asc"}:      {false, false, true, false},
		{"health_score", "desc"}:     {true, false, true, false},
		{"created_at", "desc"}:       {true, false, false, false},
		{"created_at", "asc"}:        {false, true, false, false},
	}
	for k, w := range cases {
		o, ok := orderOf(k[0], k[1])
		if !ok || o.Desc != w.desc || o.IDDesc != w.idDesc || o.Nullable != w.nullable || o.Financial != w.fin {
			t.Errorf("%v: %+v", k, o)
		}
	}
	for _, bad := range [][2]string{{"arr_cents", "asc"}, {"name", "up"}, {"", "asc"}, {"id", "asc"}} {
		if _, ok := orderOf(bad[0], bad[1]); ok {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestBindDependsOnActorSortAndFilter(t *testing.T) {
	ws := uuid.New()
	base := ListQuery{OrderBy: "name", OrderDir: "asc"}
	ref := string(bindOf("u1/internal", ws, base))
	diff := map[string]string{
		"actor": string(bindOf("u2/internal", ws, base)), "member type": string(bindOf("u1/customer", ws, base)),
		"workspace": string(bindOf("u1/internal", uuid.New(), base)),
		"sort":      string(bindOf("u1/internal", ws, ListQuery{OrderBy: "created_at", OrderDir: "asc"})),
		"dir":       string(bindOf("u1/internal", ws, ListQuery{OrderBy: "name", OrderDir: "desc"})),
		"status":    string(bindOf("u1/internal", ws, ListQuery{OrderBy: "name", OrderDir: "asc", Filter: Filter{Statuses: []string{"active"}}})),
		"q":         string(bindOf("u1/internal", ws, ListQuery{OrderBy: "name", OrderDir: "asc", Filter: Filter{Q: "a"}})),
		"archived":  string(bindOf("u1/internal", ws, ListQuery{OrderBy: "name", OrderDir: "asc", IncludeArchived: true})),
	}
	for name, b := range diff {
		if b == ref {
			t.Errorf("the binding does not depend on the %s", name)
		}
	}
	a := ListQuery{OrderBy: "name", OrderDir: "asc", First: 10, After: "x", Count: true}
	if string(bindOf("u1/internal", ws, a)) != ref {
		t.Error("page size, cursor and count must not change the binding")
	}
	o1 := ListQuery{OrderBy: "name", OrderDir: "asc", Filter: Filter{Statuses: []string{"a", "b"}}}
	o2 := ListQuery{OrderBy: "name", OrderDir: "asc", Filter: Filter{Statuses: []string{"b", "a"}}}
	if string(bindOf("u", ws, o1)) != string(bindOf("u", ws, o2)) {
		t.Error("the order of a filter list must not matter")
	}
}

func TestListSpecDefaultsAndLimits(t *testing.T) {
	s, err := specOf(ListQuery{})
	if err != nil || s.Order.Name != "name" || s.Limit != DefaultPageSize+1 || s.Order.Desc {
		t.Fatalf("%+v %v", s, err)
	}
	if s, err = specOf(ListQuery{First: MaxPageSize}); err != nil || s.Limit != MaxPageSize+1 {
		t.Fatalf("%v", err)
	}
	for _, q := range []ListQuery{{First: MaxPageSize + 1}, {First: -1}, {OrderBy: "x"}, {Filter: Filter{Q: strings.Repeat("a", 101)}}} {
		if _, err := specOf(q); err == nil {
			t.Errorf("%+v accepted", q)
		}
	}
}

func TestLikePrefixEscapes(t *testing.T) {
	if got := likePrefix(`50%_\x`); got != `50\%\_\\x%` {
		t.Fatal(got)
	}
}

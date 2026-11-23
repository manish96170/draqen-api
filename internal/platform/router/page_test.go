package router

import (
	"net/url"
	"strings"
	"testing"
)

func pageOf(q string) (Pagination, error) {
	v, _ := url.ParseQuery(q)
	return (&Request{Query: v}).Page()
}

func TestPageBounds(t *testing.T) {
	for q, want := range map[string]int{"": 50, "first=1": 1, "first=250": 250, "first=7": 7} {
		p, err := pageOf(q)
		if err != nil || p.First == nil || *p.First != want {
			t.Errorf("%q: %v %v", q, p, err)
		}
	}
	for _, q := range []string{"first=0", "first=251", "first=-1", "first=x", "first=", "first=1&first=2", "last=5", "before=x", "first=5&last=5",
		"count=yes", "after=" + strings.Repeat("a", 513), "order_by=updated_at%3Bdrop", "order_by=UPDATED", "order_by=" + strings.Repeat("a", 65)} {
		_, err := pageOf(q)
		if err == nil || code(err) == "?" {
			t.Errorf("%q accepted (%v)", q, err)
		}
	}
	p, err := pageOf("first=10&after=abc&order_by=-priority&count=true")
	if err != nil || p.After != "abc" || p.OrderBy != "-priority" || !p.Count {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestPageOf(t *testing.T) {
	cur := func(i int) (string, error) { return "c" + string(rune('0'+i)), nil }
	c, err := PageOf([]int{1, 2, 3}, 2, cur)
	if err != nil || len(c.Nodes) != 2 || !c.PageInfo.HasNextPage || *c.PageInfo.EndCursor != "c2" {
		t.Fatalf("%+v %v", c, err)
	}
	c, _ = PageOf([]int{1, 2}, 2, cur)
	if c.PageInfo.HasNextPage || *c.PageInfo.EndCursor != "c2" {
		t.Fatalf("last page: %+v", c)
	}
	c, _ = PageOf[int](nil, 2, cur)
	if c.Nodes == nil || c.PageInfo.EndCursor != nil {
		t.Fatalf("empty page: %+v", c)
	}
	src := []int{1, 2, 3}
	c, _ = PageOf(src, 2, cur)
	c.Nodes[0] = 99
	if src[0] != 1 {
		t.Fatal("Nodes aliases the input rows")
	}
}

package ratelimit

import (
	"net/url"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

func TestEstimateWorkedExamples(t *testing.T) {
	spec := router.CostSpec{PerItem: 3, ItemParam: "first", Includes: map[string]int{"children": 50}}
	cases := []struct {
		q    string
		want float64
	}{
		{"first=50", 150}, {"first=250", 750}, {"first=50&include=children", 2650}, {"first=250&include=children", 13250},
		{"first=188&include=children", 9964}, {"first=189&include=children", 10017}, {"", 150}, {"include=children", 2650},
		{"first=250&include=unknown", 750}, {"first=abc", 750}, {"first=-4", 750}, {"first=99999999999999999999", 3e6},
		{"first=0", 0.000001 * 0}, {"include=children&include=children", 2650},
	}
	for _, c := range cases {
		q, _ := url.ParseQuery(c.q)
		if got := Estimate(spec, q); got != c.want {
			t.Errorf("%q: %v want %v", c.q, got, c.want)
		}
	}
	if got := Estimate(router.CostSpec{Base: 5.2}, nil); got != 6.2 {
		t.Fatalf("write with no item param: %v", got)
	}
	if got := Estimate(router.CostSpec{}, nil); got != 1 {
		t.Fatalf("zero spec is priced at 1, got %v", got)
	}
}

func TestEstimateAboveCapAtFirst250WithInclude(t *testing.T) {
	spec := router.CostSpec{PerItem: 3, ItemParam: "first", Includes: map[string]int{"children": 50}}
	q, _ := url.ParseQuery("first=250&include=children")
	if Estimate(spec, q) <= MaxRequestCost {
		t.Fatal("must exceed the cap")
	}
}

package search

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestPerformedRedactsQueryUnlessEnabled(t *testing.T) {
	e := NewPerformed("private words", []string{"issue"}, 0, 12, false, true, "pg", false)
	if e.Query != "" || e.QueryLen != 13 || !e.Zero || e.QueryHash == "" {
		t.Fatalf("unexpected event: %+v", e)
	}
	withQuery := NewPerformed("private words", nil, 1, 1, false, false, "pg", true)
	if withQuery.Query != "private words" {
		t.Fatalf("query=%q", withQuery.Query)
	}
}

func TestSearchCostAndCharge(t *testing.T) {
	if got := SearchCost(5); got != 20.5 {
		t.Fatalf("cost=%v", got)
	}
	var c reqctx.Cost
	ChargeSearch(&c, 5)
	if got := c.Total(); got != 20.5 {
		t.Fatalf("charged=%v", got)
	}
}

package ratelimit

import (
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

// MaxRequestCost is the per-request cap of 12-api-conventions section 8; a larger estimate is rejected before execution.
const MaxRequestCost = 10000

const (
	defaultFirst = 50  // Pagination: first defaults to 50
	maxFirst     = 250 // and is at most 250; an unreadable value is priced at the maximum
	itemClamp    = 1_000_000
)

// Estimate is the declared cost computed before the query: Base + n x (PerItem + sum of the requested include bounds), where n is the
// ItemParam value (default 50, one when the route has no item parameter) and each include bound is applied per parent object (worked
// example: first=250 with a 50-child include and PerItem 3 gives 250 x 53 = 13,250). An include the spec does not list is ignored here
// (request validation rejects it). A spec without a PerItem is priced at 1 per object, never at zero, except a route with a positive Base
// and no item parameter or include (a write: "5 + 0.1 per field" is declared in Base alone, M01). A negative, NaN or infinite Base or
// PerItem is malformed policy: the estimate is +Inf, which Admit rejects as cost_exceeded before any charge (M07).
func Estimate(spec router.CostSpec, q url.Values) float64 {
	if bad(spec.Base) || bad(spec.PerItem) {
		return math.Inf(1)
	}
	per := spec.PerItem
	if per == 0 {
		per = 1
		if spec.Base > 0 && spec.ItemParam == "" && !hasInclude(spec, q) {
			per = 0
		}
	}
	seen := map[string]bool{}
	for _, name := range includes(q) {
		if n := spec.Includes[name]; n > 0 && !seen[name] {
			seen[name] = true
			per += float64(n)
		}
	}
	n := 1.0
	if spec.ItemParam != "" {
		n = items(q.Get(spec.ItemParam))
	}
	return math.Round((spec.Base+n*per)*1e6) / 1e6
}

func bad(f float64) bool { return f < 0 || math.IsNaN(f) || math.IsInf(f, 0) }

func hasInclude(spec router.CostSpec, q url.Values) bool {
	for _, name := range includes(q) {
		if spec.Includes[name] > 0 {
			return true
		}
	}
	return false
}

func includes(q url.Values) []string {
	var out []string
	for _, v := range q["include"] {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func items(v string) float64 {
	if v == "" {
		return defaultFirst
	}
	n, err := strconv.ParseInt(v, 10, 64)
	switch {
	case err != nil && !strings.ContainsAny(v, "0123456789"), n < 0:
		return maxFirst
	case err != nil, n > itemClamp:
		return itemClamp
	}
	return float64(n)
}

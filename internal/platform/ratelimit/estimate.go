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
// (request validation rejects it). A spec without a positive PerItem is priced at 1 per object, never at zero.
func Estimate(spec router.CostSpec, q url.Values) float64 {
	per := spec.PerItem
	if !(per > 0) {
		per = 1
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
	base := math.Max(0, spec.Base)
	return math.Round((base+n*per)*1e6) / 1e6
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

package oracle

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// ignoredHeaders are the only nondeterministic headers. There is deliberately no per-endpoint exemption: rate-limit, cost and policy headers
// must not differ between hidden and absent (testing-strategy 5.3).
var ignoredHeaders = map[string]bool{"Date": true, "X-Request-Id": true}

// headerValues merges map entries case-insensitively (keys visited in sorted order) into ordered values, without touching the input.
func headerValues(h http.Header) map[string][]string {
	out := map[string][]string{}
	for _, k := range slices.Sorted(maps.Keys(h)) {
		c := http.CanonicalHeaderKey(strings.TrimSpace(k))
		if !ignoredHeaders[c] {
			out[c] = append(out[c], h[k]...)
		}
	}
	return out
}

func compareHeaders(name string, hidden, absent http.Header) []Finding {
	h, a := headerValues(hidden), headerValues(absent)
	keys := map[string]bool{}
	for k := range h {
		keys[k] = true
	}
	for k := range a {
		keys[k] = true
	}
	var out []Finding
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		if !slices.Equal(h[k], a[k]) {
			out = append(out, Finding{Endpoint: name, Kind: KindHeader, Detail: fmt.Sprintf("%s differs (hidden %d values, absent %d values)", k, len(h[k]), len(a[k]))})
		}
	}
	return out
}

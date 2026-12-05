package conformance

import (
	"fmt"
	"sort"

	"github.com/getkin/kin-openapi/openapi3"
)

// exampleOf picks the explicit example, then the first named example (sorted), then the schema example, then the schema default.
func exampleOf(ex any, exs openapi3.Examples, s *openapi3.SchemaRef) (any, bool) {
	if ex != nil {
		return ex, true
	}
	names := make([]string, 0, len(exs))
	for n := range exs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if e := exs[n]; e != nil && e.Value != nil && e.Value.Value != nil {
			return e.Value.Value, true
		}
	}
	if s != nil && s.Value != nil {
		if s.Value.Example != nil {
			return s.Value.Example, true
		}
		if s.Value.Default != nil {
			return s.Value.Default, true
		}
	}
	return nil, false
}

func lowest2xx(op *openapi3.Operation) int {
	best := 0
	for k := range op.Responses.Map() {
		var n int
		if _, err := fmt.Sscanf(k, "%d", &n); err == nil && n >= 200 && n < 300 && (best == 0 || n < best) {
			best = n
		}
	}
	return best
}

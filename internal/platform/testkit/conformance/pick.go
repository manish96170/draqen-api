package conformance

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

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

func has2xx(op *openapi3.Operation) bool {
	for k := range op.Responses.Map() {
		var n int
		if _, err := fmt.Sscanf(k, "%d", &n); err == nil && n >= 200 && n < 300 {
			return true
		}
	}
	return false
}

// serverPrefix is the path of the first server URL: "/v1" for "/v1" and for "https://host/v1". The host plays no part in in-process
// requests. A server URL that does not parse is used as written.
func serverPrefix(doc *openapi3.T) string {
	if len(doc.Servers) == 0 {
		return ""
	}
	raw := doc.Servers[0].URL
	if u, err := url.Parse(raw); err == nil {
		raw = u.EscapedPath()
	}
	return strings.TrimRight(raw, "/")
}

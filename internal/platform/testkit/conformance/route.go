package conformance

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// declared enforces what kin-openapi skips for HEAD requests and redirects: the status is declared by the operation (or by `default`) and
// every header the declaration marks required is present. For every other exchange kin-openapi repeats these checks and adds value checks.
func declared(op *openapi3.Operation, res *http.Response) error {
	r := op.Responses.Status(res.StatusCode)
	if r == nil {
		r = op.Responses.Default()
	}
	if r == nil || r.Value == nil {
		return fmt.Errorf("response: status %d is not declared by operation %s", res.StatusCode, op.OperationID)
	}
	for name, h := range r.Value.Headers {
		if h.Value != nil && h.Value.Required && res.Header.Get(name) == "" {
			return fmt.Errorf("response: required header %s missing", name)
		}
	}
	return nil
}

// relative copies the request for validation: the body comes from GetBody (the caller's request is not consumed), the matching server
// prefix of the document is dropped from the path (a path outside every server path is an error, never a match), and the path is the escaped form, so an encoded slash (a%2Fb) stays inside one segment while the
// route matches; Check unescapes the matched parameters.
func (c *Checker) relative(req *http.Request) (*http.Request, error) {
	r := req.Clone(req.Context())
	if req.GetBody != nil {
		if b, err := req.GetBody(); err == nil {
			r.Body = b
		}
	}
	u := *req.URL
	p := u.EscapedPath()
	prefix, ok := c.match(p)
	if !ok {
		return nil, fmt.Errorf("route: path %q is outside the server paths %q of the document", p, c.prefixes)
	}
	u.Path = strings.TrimPrefix(p, prefix)
	u.RawPath = ""
	r.URL = &u
	return r, nil
}

// match returns the longest server path that p equals or is below (on a segment boundary); the empty path matches everything.
func (c *Checker) match(p string) (string, bool) {
	best, found := "", false
	for _, s := range c.prefixes {
		if (s == "" || p == s || strings.HasPrefix(p, s+"/")) && (!found || len(s) > len(best)) {
			best, found = s, true
		}
	}
	return best, found
}

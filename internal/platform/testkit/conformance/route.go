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

// relative copies the request for validation: the body comes from GetBody (the caller's request is not consumed), the server prefix of
// the document is dropped from the path (a path outside the prefix is an error, never a match), and the path is the escaped form, so an encoded slash (a%2Fb) stays inside one segment while the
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
	if c.prefix != "" && p != c.prefix && !strings.HasPrefix(p, c.prefix+"/") {
		return nil, fmt.Errorf("route: path %q is outside the server path %q of the document", p, c.prefix)
	}
	u.Path = strings.TrimPrefix(p, c.prefix)
	u.RawPath = ""
	r.URL = &u
	return r, nil
}

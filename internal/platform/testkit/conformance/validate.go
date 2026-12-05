package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"
)

const problemType = "application/problem+json"

func init() {
	openapi3filter.RegisterBodyDecoder(problemType, openapi3filter.JSONBodyDecoder)
}

// Checker validates request and response pairs against one document.
type Checker struct {
	doc    *openapi3.T
	rt     routers.Router
	prefix string
}

// NewChecker builds the route table of the document.
func NewChecker(doc *openapi3.T) (*Checker, error) {
	cp := *doc
	cp.Servers = nil
	rt, err := legacy.NewRouter(&cp)
	if err != nil {
		return nil, fmt.Errorf("conformance: router: %w", err)
	}
	prefix := ""
	if len(doc.Servers) > 0 {
		prefix = strings.TrimRight(doc.Servers[0].URL, "/")
	}
	return &Checker{doc: doc, rt: rt, prefix: prefix}, nil
}

// Check validates one exchange. The request must itself satisfy the contract (an example that breaks it is a harness failure); the response
// must match a declared status, content type, body schema and declared headers; every 4xx and 5xx body must be a `Problem` served as
// application/problem+json (unless the operation declares that status with its own non-problem content, as /health does for 503); the
// header rules of CheckHeaders hold.
func (c *Checker) Check(ctx context.Context, req *http.Request, res *http.Response) error {
	req = c.relative(req)
	route, params, err := c.rt.FindRoute(req)
	if err != nil {
		return fmt.Errorf("route: %w", err)
	}
	in := &openapi3filter.RequestValidationInput{
		Request: req, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
	}
	if err := openapi3filter.ValidateRequest(ctx, in); err != nil {
		return fmt.Errorf("example request: %w", err)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	out := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: in, Status: res.StatusCode, Header: res.Header,
		Body:    io.NopCloser(bytes.NewReader(body)),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	if err := openapi3filter.ValidateResponse(ctx, out); err != nil {
		return fmt.Errorf("response: %w", err)
	}
	if res.StatusCode >= http.StatusBadRequest {
		if err := c.checkProblem(route.Operation, res, body); err != nil {
			return err
		}
	}
	return CheckHeaders(res.Header, res.StatusCode)
}

func (c *Checker) checkProblem(op *openapi3.Operation, res *http.Response, body []byte) error {
	if !strings.HasPrefix(res.Header.Get("Content-Type"), problemType) {
		if declaresOwnBody(op, res.StatusCode) {
			return nil
		}
		return fmt.Errorf("error response %d is not %s", res.StatusCode, problemType)
	}
	return c.CheckProblem(body)
}

// relative drops the server prefix (/v1) of the document from the request path: paths of the document are relative to it.
func (c *Checker) relative(req *http.Request) *http.Request {
	r := req.Clone(req.Context())
	r.URL.Path = strings.TrimPrefix(r.URL.Path, c.prefix)
	r.URL.RawPath = ""
	return r
}

// CheckProblem validates a body against the `Problem` schema of the document.
func (c *Checker) CheckProblem(body []byte) error {
	ref := c.doc.Components.Schemas["Problem"]
	if ref == nil || ref.Value == nil {
		return fmt.Errorf("document has no Problem schema")
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return fmt.Errorf("problem body is not JSON: %w", err)
	}
	if err := ref.Value.VisitJSON(v); err != nil {
		return fmt.Errorf("problem body: %w", err)
	}
	return nil
}

// declaresOwnBody reports whether the operation declares the status with JSON content other than a Problem.
func declaresOwnBody(op *openapi3.Operation, status int) bool {
	r := op.Responses.Status(status)
	if r == nil || r.Value == nil {
		return false
	}
	_, isJSON := r.Value.Content["application/json"]
	_, isProblem := r.Value.Content[problemType]
	return isJSON && !isProblem
}

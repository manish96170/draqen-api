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
	// Headers is the required header profile; the zero value is the full contract (see HeaderProfile).
	Headers HeaderProfile
	doc     *openapi3.T
	rt      routers.Router
	prefix  string
}

// ownBodyErrors are the only documented error statuses whose declared body is not a Problem: the /health 503 answers with the Health body.
var ownBodyErrors = map[string]int{"getHealth": http.StatusServiceUnavailable}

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
	op := route.Operation
	if err := declared(op, res); err != nil {
		return err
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
		if err := c.checkProblem(op, res, body); err != nil {
			return err
		}
	}
	return CheckHeaders(res.Header, res.StatusCode, c.Headers)
}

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

func (c *Checker) checkProblem(op *openapi3.Operation, res *http.Response, body []byte) error {
	if want, ok := ownBodyErrors[op.OperationID]; ok && want == res.StatusCode {
		return nil
	}
	if !strings.HasPrefix(res.Header.Get("Content-Type"), problemType) {
		return fmt.Errorf("error response %d is not %s", res.StatusCode, problemType)
	}
	return c.CheckProblem(body)
}

// relative copies the request for validation (restoring the body from GetBody, so the caller's request is not consumed) and drops the server prefix (/v1) of the document from the request path: paths of the document are relative to it.
func (c *Checker) relative(req *http.Request) *http.Request {
	r := req.Clone(req.Context())
	if req.GetBody != nil {
		if b, err := req.GetBody(); err == nil {
			r.Body = b
		}
	}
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
	if err := ref.Value.VisitJSON(v, openapi3.EnableJSONSchema2020()); err != nil {
		return fmt.Errorf("problem body: %w", err)
	}
	return nil
}

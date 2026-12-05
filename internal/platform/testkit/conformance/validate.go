package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"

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
	Headers  HeaderProfile
	doc      *openapi3.T
	rt       routers.Router
	prefixes []string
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
	return &Checker{doc: doc, rt: rt, prefixes: serverPrefixes(doc)}, nil
}

// Check validates one exchange. The request must itself satisfy the contract (an example that breaks it is a harness failure); the response
// must match a declared status, content type, body schema and declared headers; every 4xx and 5xx body must be a `Problem` served as
// application/problem+json (unless the operation declares that status with its own non-problem content, as /health does for 503); the
// header rules of CheckHeaders hold.
func (c *Checker) Check(ctx context.Context, req *http.Request, res *http.Response) error {
	req, err := c.relative(req)
	if err != nil {
		return err
	}
	route, params, err := c.rt.FindRoute(req)
	if err != nil {
		return fmt.Errorf("route: %w", err)
	}
	for k, p := range params {
		if params[k], err = url.PathUnescape(p); err != nil {
			return fmt.Errorf("route: path parameter %q: %w", k, err)
		}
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

func (c *Checker) checkProblem(op *openapi3.Operation, res *http.Response, body []byte) error {
	if want, ok := ownBodyErrors[op.OperationID]; ok && want == res.StatusCode {
		return nil
	}
	if mt, _, err := mime.ParseMediaType(res.Header.Get("Content-Type")); err != nil || mt != problemType {
		return fmt.Errorf("error response %d is not %s", res.StatusCode, problemType)
	}
	return c.CheckProblem(body)
}

// CheckProblem validates a body against the `Problem` schema of the document.
func (c *Checker) CheckProblem(body []byte) error {
	var ref *openapi3.SchemaRef
	if c.doc.Components != nil {
		ref = c.doc.Components.Schemas["Problem"]
	}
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

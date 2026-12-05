package conformance

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// Doer sends a request and returns the response; a test may point it at its own server.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// HandlerDoer serves each request in process, so no socket is opened.
type HandlerDoer struct{ http.Handler }

func (d HandlerDoer) Do(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	d.ServeHTTP(rec, req)
	return rec.Result(), nil
}

// Options: Header is added to every request (a bearer credential for example); ExamplesDir is contract/examples or empty.
type Options struct {
	Header      http.Header
	ExamplesDir string
}

// Run executes the example request of every operation as a subtest and fails on any mismatch. It fails when the document has operations but
// no case ran, and when a case wants a status the response does not have.
func Run(t *testing.T, doc *openapi3.T, d Doer, o Options) {
	t.Helper()
	cases, err := Cases(doc, o.ExamplesDir)
	if err != nil {
		t.Fatal(err)
	}
	if Operations(doc) > 0 && len(cases) == 0 {
		t.Fatal("conformance: no example cases for a document with operations")
	}
	c, err := NewChecker(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, cs := range cases {
		t.Run(cs.OperationID+"/"+cs.Name, func(t *testing.T) {
			if err := runCase(context.Background(), c, d, cs, o); err != nil {
				t.Error(err)
			}
		})
	}
}

func runCase(ctx context.Context, c *Checker, d Doer, cs Case, o Options) error {
	req, err := cs.Request()
	if err != nil {
		return err
	}
	for k, v := range o.Header {
		if req.Header.Get(k) == "" {
			req.Header[k] = v
		}
	}
	res, err := d.Do(req.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if cs.WantStatus != 0 && res.StatusCode != cs.WantStatus {
		return fmt.Errorf("status %d, want %d", res.StatusCode, cs.WantStatus)
	}
	return c.Check(ctx, req, res)
}

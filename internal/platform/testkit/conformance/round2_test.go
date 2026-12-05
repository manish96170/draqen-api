package conformance_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

const absSpec = `
openapi: 3.1.0
info: {title: t, version: "1"}
servers: [{url: "https://api.example.test/v1"}]
paths:
  /things/{id}:
    get:
      operationId: getThing
      parameters: [{name: id, in: path, required: true, schema: {type: string, enum: ["a/b"]}, example: "a/b"}]
      responses:
        "200": {description: ok}
        "409": {description: clash, content: {application/problem+json: {schema: {$ref: '#/components/schemas/Problem'}}}}
components:
  schemas:
    Problem: {type: object, required: [code], properties: {code: {type: string}}}
`

func absChecker(t *testing.T) (*conformance.Checker, *openapi3.T) {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromData([]byte(absSpec))
	if err != nil {
		t.Fatal(err)
	}
	c, err := conformance.NewChecker(doc)
	if err != nil {
		t.Fatal(err)
	}
	c.Headers = conformance.RequestIDOnly
	return c, doc
}

// An absolute server URL reduces to its path, and an encoded slash stays one path segment through route matching.
func TestAbsoluteServerURLAndEncodedSlash(t *testing.T) {
	c, doc := absChecker(t)
	cases, err := conformance.Cases(doc, "")
	if err != nil || len(cases) != 1 {
		t.Fatalf("cases = %v, %v", cases, err)
	}
	req, err := cases[0].Request()
	if err != nil {
		t.Fatal(err)
	}
	if got := req.URL.EscapedPath(); got != "/v1/things/a%2Fb" {
		t.Fatalf("escaped path = %q", got)
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Request-Id", "r1")
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if err := c.Check(context.Background(), req, rec.Result()); err != nil {
		t.Fatalf("a%%2Fb did not match: %v", err)
	}
}

func TestProblemMediaTypeIsParsed(t *testing.T) {
	c, _ := absChecker(t)
	body := `{"code":"x"}`
	ok := []string{"application/problem+json", "application/problem+json; charset=utf-8", "Application/Problem+JSON"}
	for _, ct := range ok {
		if err := send(t, c, http.MethodGet, "/v1/things/a%2Fb", 409, ct, body); err != nil {
			t.Errorf("%q rejected: %v", ct, err)
		}
	}
	for _, ct := range []string{"application/problem+json-evil", "application/problem+jsonx; a=b", "text/plain", ""} {
		if err := send(t, c, http.MethodGet, "/v1/things/a%2Fb", 409, ct, body); err == nil {
			t.Errorf("%q accepted", ct)
		}
	}
}

func TestLoadRefusesASymlinkLeavingTheDirectory(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.yaml"), []byte("A: {type: string}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	body := "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    A: {$ref: 'link/secret.yaml#/A'}\n"
	if err := os.WriteFile(filepath.Join(dir, "spec.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := conformance.Load(filepath.Join(dir, "spec.yaml"))
	if err == nil || !strings.Contains(err.Error(), "leaves the contract directory") {
		t.Fatalf("err = %v", err)
	}
	// A symlink that stays inside the directory is fine.
	if err := os.WriteFile(filepath.Join(dir, "real.yaml"), []byte("A: {type: string}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "real.yaml"), filepath.Join(dir, "alias.yaml")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	ok := strings.Replace(body, "link/secret.yaml", "alias.yaml", 1)
	if err := os.WriteFile(filepath.Join(dir, "ok.yaml"), []byte(ok), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := conformance.Load(filepath.Join(dir, "ok.yaml")); err != nil {
		t.Errorf("inside symlink refused: %v", err)
	}
}

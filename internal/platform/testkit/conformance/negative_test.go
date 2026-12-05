package conformance_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

const inlineSpec = `
openapi: 3.1.0
info: {title: t, version: "1"}
servers: [{url: /v1}]
paths:
  /things/{id}:
    get:
      operationId: getThing
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}, example: t1}
      responses:
        "200": {description: ok, content: {application/json: {schema: {type: object, required: [id], properties: {id: {type: string}}}}}}
        "404": {description: gone, content: {application/problem+json: {schema: {$ref: '#/components/schemas/Problem'}}}}
  /noexample/{id}:
    get:
      operationId: noExample
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}}
      responses: {"200": {description: ok}}
components:
  schemas:
    Problem: {type: object, required: [type, code, status], properties: {type: {type: string}, code: {type: string}, status: {type: integer}}}
`

func inline(t *testing.T) (*conformance.Checker, *openapi3.T) {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromData([]byte(inlineSpec))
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

func exchange(t *testing.T, c *conformance.Checker, status int, ctype, body string, hdr map[string]string) error {
	t.Helper()
	rec := httptest.NewRecorder()
	for k, v := range hdr {
		rec.Header().Set(k, v)
	}
	rec.Header().Set("Content-Type", ctype)
	rec.WriteHeader(status)
	_, _ = rec.WriteString(body)
	req := httptest.NewRequest(http.MethodGet, "/v1/things/t1", nil)
	return c.Check(context.Background(), req, rec.Result())
}

func TestCheckerRejectsContractViolations(t *testing.T) {
	c, _ := inline(t)
	rid := map[string]string{"X-Request-Id": "r1"}
	good := `{"id":"t1"}`
	if err := exchange(t, c, 200, "application/json", good, rid); err != nil {
		t.Fatalf("valid exchange rejected: %v", err)
	}
	prob := `{"type":"https://x/errors/not_found","code":"not_found","status":404}`
	if err := exchange(t, c, 404, "application/problem+json", prob, rid); err != nil {
		t.Fatalf("valid problem rejected: %v", err)
	}
	bad := []struct {
		name, ctype, body, want string
		status                  int
		hdr                     map[string]string
	}{
		{"body without required field", "application/json", `{}`, "response", 200, rid},
		{"undeclared status", "application/json", good, "response", 201, rid},
		{"error is not a problem", "application/json", prob, "response", 404, rid},
		{"problem missing code", "application/problem+json", `{"type":"x","status":404}`, "response", 404, rid},
		{"no request id", "application/json", good, "X-Request-Id", 200, nil},
		{"bad request id", "application/json", good, "X-Request-Id", 200, map[string]string{"X-Request-Id": "a b"}},
		{"incomplete rate group", "application/json", good, "group incomplete", 200,
			map[string]string{"X-Request-Id": "r1", "X-RateLimit-Requests-Limit": "10"}},
		{"remaining above limit", "application/json", good, "above", 200, map[string]string{"X-Request-Id": "r1",
			"X-RateLimit-Requests-Limit": "1", "X-RateLimit-Requests-Remaining": "2", "X-RateLimit-Requests-Reset": "5"}},
	}
	for _, b := range bad {
		err := exchange(t, c, b.status, b.ctype, b.body, b.hdr)
		if err == nil || !strings.Contains(err.Error(), b.want) {
			t.Errorf("%s: err = %v, want containing %q", b.name, err, b.want)
		}
	}
}

func TestCasesRequireAnExampleForEveryRequiredParameter(t *testing.T) {
	_, doc := inline(t)
	if _, err := conformance.Cases(doc, ""); err == nil || !strings.Contains(err.Error(), "no example") {
		t.Fatalf("err = %v, want a missing example error", err)
	}
}

func TestRunPassesAConformingHandler(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData([]byte(inlineSpec))
	if err != nil {
		t.Fatal(err)
	}
	doc.Paths.Delete("/noexample/{id}")
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Request-Id", "r1")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"t1"}`))
	})
	conformance.Run(t, doc, conformance.HandlerDoer{Handler: h}, conformance.Options{Headers: conformance.RequestIDOnly})
}

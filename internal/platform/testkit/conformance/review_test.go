package conformance_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

const reviewSpec = `
openapi: 3.1.0
info: {title: t, version: "1"}
servers: [{url: /v1}]
paths:
  /things/{id}:
    get:
      operationId: getThing
      parameters: [{name: id, in: path, required: true, schema: {type: string}, example: t1}]
      responses:
        "200": {description: ok}
        "409": {description: clash, content: {application/json: {schema: {type: object}}}}
    head:
      operationId: headThing
      parameters: [{name: id, in: path, required: true, schema: {type: string}, example: t1}]
      responses: {"200": {description: ok}}
  /health:
    get:
      operationId: getHealth
      responses:
        "200": {description: ok}
        "503": {description: degraded, content: {application/json: {schema: {type: object}}}}
  /echo:
    post:
      operationId: echo
      requestBody: {required: true, content: {application/json: {schema: {type: object, required: [n], properties: {n: {type: integer}}}, example: {n: 1}}}}
      responses:
        "200": {description: ok}
        "201": {description: created}
components:
  schemas:
    Problem: {type: object, required: [code], properties: {code: {const: boom}}}
`

func review(t *testing.T) (*conformance.Checker, *openapi3.T) {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromData([]byte(reviewSpec))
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

func send(t *testing.T, c *conformance.Checker, method, path string, status int, ctype, body string) error {
	t.Helper()
	rec := httptest.NewRecorder()
	rec.Header().Set("X-Request-Id", "r1")
	rec.Header().Set("Content-Type", ctype)
	rec.WriteHeader(status)
	_, _ = rec.WriteString(body)
	return c.Check(context.Background(), httptest.NewRequest(method, path, nil), rec.Result())
}

func TestHeadAndRedirectsStillNeedADeclaredStatus(t *testing.T) {
	c, _ := review(t)
	if err := send(t, c, http.MethodHead, "/v1/things/t1", http.StatusCreated, "", ""); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Errorf("HEAD 201: err = %v", err)
	}
	if err := send(t, c, http.MethodGet, "/v1/things/t1", http.StatusTemporaryRedirect, "", ""); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Errorf("redirect: err = %v", err)
	}
	if err := send(t, c, http.MethodHead, "/v1/things/t1", http.StatusOK, "", ""); err != nil {
		t.Errorf("declared HEAD 200: %v", err)
	}
}

func TestProblemUsesJSONSchema2020(t *testing.T) {
	c, _ := review(t)
	p := "application/problem+json"
	if err := send(t, c, http.MethodGet, "/v1/things/t1", 409, p, `{"code":"other"}`); err == nil {
		t.Error("a 3.1 const violation passed")
	}
	if err := c.CheckProblem([]byte(`{"code":"other"}`)); err == nil {
		t.Error("CheckProblem ignored const")
	}
	if err := c.CheckProblem([]byte(`{"code":"boom"}`)); err != nil {
		t.Errorf("valid problem: %v", err)
	}
}

func TestOnlyHealth503MaySkipTheProblemShape(t *testing.T) {
	c, _ := review(t)
	if err := send(t, c, http.MethodGet, "/v1/things/t1", 409, "application/json", `{}`); err == nil {
		t.Error("a declared non-problem JSON 409 passed")
	}
	if err := send(t, c, http.MethodGet, "/v1/health", 503, "application/json", `{}`); err != nil {
		t.Errorf("health 503: %v", err)
	}
}

func TestStrictProfileNeedsTheRateLimitHeaders(t *testing.T) {
	c, _ := review(t)
	c.Headers = conformance.StrictHeaders
	err := send(t, c, http.MethodGet, "/v1/things/t1", 200, "application/json", `{}`)
	if err == nil || !strings.Contains(err.Error(), "X-Complexity") {
		t.Fatalf("omitted groups passed: %v", err)
	}
}

func TestRunGivesTheHandlerItsOwnBody(t *testing.T) {
	_, doc := review(t)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/echo" && !strings.Contains(string(b), `"n"`) {
			t.Errorf("handler got body %q", b)
		}
		w.Header().Set("X-Request-Id", "r1")
		if r.URL.Path == "/v1/echo" {
			w.WriteHeader(http.StatusCreated) // any declared 2xx is accepted, not only the lowest
		}
	})
	conformance.Run(t, doc, conformance.HandlerDoer{Handler: h}, conformance.Options{Headers: conformance.RequestIDOnly})
}

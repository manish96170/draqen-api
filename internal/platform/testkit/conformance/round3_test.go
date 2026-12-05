package conformance_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

func TestPathOutsideTheServerPrefixMatchesNothing(t *testing.T) {
	doc, err := conformance.Load(filepath.Join(contractDir, "platform.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := conformance.NewChecker(doc)
	if err != nil {
		t.Fatal(err)
	}
	c.Headers = conformance.RequestIDOnly
	for _, path := range []string{"/health", "/v1health", "/v2/health"} {
		err := send(t, c, http.MethodGet, path, http.StatusOK, "application/json", `{"status":"ok"}`)
		if err == nil || !strings.Contains(err.Error(), "outside the server path") {
			t.Errorf("%s: err = %v", path, err)
		}
	}
	if err := send(t, c, http.MethodGet, "/v1/health", http.StatusOK, "application/json", `{"status":"ok"}`); err != nil {
		t.Errorf("/v1/health: %v", err)
	}
}

func TestDocumentWithoutComponentsReportsAMissingProblem(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData([]byte(`
openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /x:
    get:
      operationId: getX
      responses:
        "200": {description: ok}
        "404": {description: gone, content: {application/problem+json: {schema: {type: object}}}}
`))
	if err != nil {
		t.Fatal(err)
	}
	c, err := conformance.NewChecker(doc)
	if err != nil {
		t.Fatal(err)
	}
	c.Headers = conformance.RequestIDOnly
	if err := c.CheckProblem([]byte(`{}`)); err == nil || !strings.Contains(err.Error(), "no Problem schema") {
		t.Errorf("CheckProblem: %v", err)
	}
	err = send(t, c, http.MethodGet, "/x", http.StatusNotFound, "application/problem+json", `{}`)
	if err == nil || !strings.Contains(err.Error(), "no Problem schema") {
		t.Errorf("error response: %v", err)
	}
}

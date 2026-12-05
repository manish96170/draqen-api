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

func serversChecker(t *testing.T, servers string) *conformance.Checker {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromData([]byte(`
openapi: 3.1.0
info: {title: t, version: "1"}
servers: ` + servers + `
paths:
  /health:
    get:
      operationId: getHealth
      responses: {"200": {description: ok}}
`))
	if err != nil {
		t.Fatal(err)
	}
	c, err := conformance.NewChecker(doc)
	if err != nil {
		t.Fatal(err)
	}
	c.Headers = conformance.RequestIDOnly
	return c
}

func TestEveryDeclaredServerPathIsAccepted(t *testing.T) {
	c := serversChecker(t, `[{url: /v1}, {url: "https://api.example.test/v2/"}]`)
	for path, ok := range map[string]bool{"/v1/health": true, "/v2/health": true, "/v3/health": false, "/health": false, "/v2x/health": false} {
		err := send(t, c, http.MethodGet, path, http.StatusOK, "application/json", `{}`)
		if ok != (err == nil) {
			t.Errorf("%s: ok=%v err=%v", path, ok, err)
		}
	}
}

func TestServerWithoutPathAcceptsEverythingAndLongestPrefixWins(t *testing.T) {
	get := func(c *conformance.Checker, path string) error {
		return send(t, c, http.MethodGet, path, http.StatusOK, "application/json", `{}`)
	}
	for _, servers := range []string{`[{url: "https://api.example.test"}]`, `[{url: /}]`, `[{url: /v1}, {url: /}]`} {
		c := serversChecker(t, servers)
		if err := get(c, "/health"); err != nil {
			t.Errorf("%s /health: %v", servers, err)
		}
		// Never "outside the server paths": a path-less server lets every path reach route matching, where an unknown route fails.
		if err := get(c, "/zzz/health"); err == nil || strings.Contains(err.Error(), "outside the server paths") {
			t.Errorf("%s /zzz/health: %v", servers, err)
		}
	}
	c := serversChecker(t, `[{url: /}, {url: /v1}]`)
	if err := get(c, "/v1/health"); err != nil {
		t.Errorf("longest prefix /v1 not used: %v", err)
	}
	if err := get(c, "/health"); err != nil {
		t.Errorf("/ not used: %v", err)
	}
	if err := get(c, "/v1/v1/health"); err == nil {
		t.Error("/v1/v1/health matched")
	}
}

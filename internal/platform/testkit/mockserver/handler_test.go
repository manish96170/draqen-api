package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

const contractDir = "../../../../contract"

const frag = `openapi: 3.0.3
info: {title: t, version: "1"}
servers: [{url: /v1}]
paths:
  /things/{id}:
    parameters: [{name: id, in: path, required: true, schema: {type: string}}]
    get:
      operationId: getThing
      responses:
        "200":
          description: ok
          content: {application/json: {example: {id: "x"}}}
        "404": {description: gone}
    delete:
      operationId: deleteThing
      responses: {"204": {description: ok}}
  /things/all:
    get:
      operationId: allThings
      responses:
        "200":
          description: ok
          content: {application/json: {schema: {type: object, example: {all: true}}}}
  /bare:
    get:
      operationId: bare
      responses:
        "200": {description: ok, content: {application/json: {schema: {type: object}}}}
`

func serveOne(t *testing.T, s *Server, method, path, prefer string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if prefer != "" {
		req.Header.Set("Prefer", prefer)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestServesDeclaredExamples(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "t.yaml"), []byte(frag), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, path, prefer, body string
		status                     int
	}{
		{"GET", "/v1/things/7", "", `{"id":"x"}`, 200},
		{"GET", "/v1/things/all", "", `{"all":true}`, 200},
		{"DELETE", "/v1/things/7", "", "", 204},
		{"GET", "/v1/bare", "", "", 501},
		{"GET", "/v1/things/7", "code=404", "", 404},
		{"GET", "/v1/things/7", "code=999", "", 501},
		{"POST", "/v1/bare", "", "", 405},
		{"GET", "/v1/nope", "", "", 404},
		{"GET", "/v1/things//", "", "", 404},
	} {
		rec := serveOne(t, s, c.method, c.path, c.prefer)
		if rec.Code != c.status || (c.body != "" && rec.Body.String() != c.body+"\n") || rec.Header().Get("X-Request-Id") == "" {
			t.Errorf("%s %s %q: %d %q", c.method, c.path, c.prefer, rec.Code, rec.Body.String())
		}
		if c.status >= 400 && rec.Body.Len() > 0 && rec.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s %s: error is not problem+json", c.method, c.path)
		}
	}
}

func TestRefusesEmptyOrBrokenContractDir(t *testing.T) {
	if _, err := New(t.TempDir()); err == nil {
		t.Fatal("an empty directory must be refused")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.yaml"), []byte("openapi: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir); err == nil {
		t.Fatal("a broken fragment must be refused")
	}
}

// Every 2xx answer the mock gives for the real contract is a valid response of its operation; operations without an example are 501.
func TestRealContractAnswersValidate(t *testing.T) {
	s, err := New(contractDir)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(contractDir, "*.yaml"))
	served := 0
	for _, f := range files {
		if skipFiles[filepath.Base(f)] {
			continue
		}
		doc, err := conformance.Load(f)
		if err != nil {
			t.Fatal(err)
		}
		chk, err := conformance.NewChecker(doc)
		if err != nil {
			t.Fatal(err)
		}
		cases, err := conformance.Cases(doc, "")
		if err != nil {
			continue
		}
		for _, c := range cases {
			req, err := c.Request()
			if err != nil {
				continue
			}
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, req)
			if rec.Code == http.StatusNotImplemented {
				continue
			}
			served++
			chk.Headers = conformance.RequestIDOnly
			if err := chk.Check(context.Background(), req, rec.Result()); err != nil {
				t.Errorf("%s %s: %v", filepath.Base(f), c.OperationID, err)
			}
		}
	}
	t.Logf("operations served with an example: %d (the contract fragments carry few explicit examples today)", served)
}

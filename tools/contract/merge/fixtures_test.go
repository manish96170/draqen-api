package merge

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const baseYAML = `openapi: 3.1.0
info: {title: T, version: 1.0.0}
servers: [{url: /v1}]
security: [{bearerAuth: []}]
paths: {}
components:
  securitySchemes:
    bearerAuth: {type: http, scheme: bearer}
`

const commonYAML = `openapi: 3.1.0
info: {title: common, version: 1.0.0}
paths: {}
components:
  schemas:
    Id: {type: string, format: uuid}
    Problem: {type: object, properties: {code: {type: string}}}
  responses:
    NotFound: {description: nf, content: {application/problem+json: {schema: {$ref: '#/components/schemas/Problem'}}}}
`

func op(id, extra string) string {
	return "      operationId: " + id + "\n      tags: [t]\n      responses:\n        \"404\": {$ref: 'common.yaml#/components/responses/NotFound'}\n" + extra
}

func mod(path, method, id, comps string) string {
	s := "openapi: 3.1.0\ninfo: {title: m, version: 0.0.0}\npaths:\n  " + path + ":\n    " + method + ":\n" + op(id, "")
	if comps != "" {
		s += "components:\n" + comps
	}
	return s
}

func write(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if _, ok := files["_base.yaml"]; !ok {
		files["_base.yaml"] = baseYAML
	}
	if _, ok := files["common.yaml"]; !ok {
		files["common.yaml"] = commonYAML
	}
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func render(t *testing.T, files map[string]string) (map[string][]byte, error) {
	t.Helper()
	return Render(write(t, files))
}

func wantCode(t *testing.T, files map[string]string, code, detail string) {
	t.Helper()
	_, err := render(t, files)
	ps, ok := err.(Problems)
	if !ok {
		t.Fatalf("want problems with %s, got %v", code, err)
	}
	for _, p := range ps {
		if p.Code == code && strings.Contains(p.Detail, detail) {
			return
		}
	}
	t.Fatalf("want %s containing %q, got %v", code, detail, ps)
}

var (
	repoOnce sync.Once
	repoOut  map[string][]byte
	repoErr  error
)

// repoRender is Render("../../../contract") computed once per test binary. The result is shared, so tests must not modify it.
func repoRender(t *testing.T) map[string][]byte {
	t.Helper()
	repoOnce.Do(func() { repoOut, repoErr = Render("../../../contract") })
	if repoErr != nil {
		t.Fatal(repoErr)
	}
	return repoOut
}

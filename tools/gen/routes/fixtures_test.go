package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const opTmpl = `openapi: 3.1.0
servers: [{url: /v1}]
paths:
  /things/{id}:
    post:
      operationId: makeThing
      x-permissions: [thing.write]
      x-entitlement: null
      BODY
      responses: {"200": {description: ok}}
`

// parseOne parses a single operation whose extension lines replace BODY.
func parseOne(t *testing.T, body string) (Entry, *Problems) {
	t.Helper()
	p := &Problems{}
	es := parseDoc("t.yaml", []byte(strings.Replace(opTmpl, "BODY", body, 1)), "/v1", p)
	if len(es) != 1 {
		return Entry{}, p
	}
	return es[0], p
}

func writeFiles(t *testing.T, files map[string]string) []string {
	t.Helper()
	dir := t.TempDir()
	var out []string
	for n, c := range files {
		f := filepath.Join(dir, n)
		if err := os.WriteFile(f, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

func hasMsg(list []string, sub string) bool {
	for _, m := range list {
		if strings.Contains(m, sub) {
			return true
		}
	}
	return false
}

func writeFilesIn(t *testing.T, dir string, files map[string]string) []string {
	t.Helper()
	var out []string
	for n, c := range files {
		f := filepath.Join(dir, n)
		if err := os.WriteFile(f, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

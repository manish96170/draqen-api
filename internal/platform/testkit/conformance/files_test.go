package conformance_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

const filesSpec = `
openapi: 3.1.0
info: {title: t, version: "1"}
servers: [{url: /v1}]
paths:
  /items/{id}:
    get:
      operationId: getItem
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}}
        - {name: kind, in: query, required: true, schema: {type: string}}
      responses: {"200": {description: ok}}
`

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, "items", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestExampleFilesSupplyRequiredInputsAndSeedIsReserved(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData([]byte(filesSpec))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conformance.Cases(doc, ""); err == nil || !strings.Contains(err.Error(), "no example") {
		t.Fatalf("without files: %v", err)
	}
	dir := t.TempDir()
	write(t, dir, "seed.json", `{"issues": []}`)
	write(t, dir, "getItem.basic.json", `{"path": {"id": "a b/c"}, "query": {"kind": "x"}, "status": 200}`)
	cases, err := conformance.Cases(doc, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || cases[0].Name != "basic" || cases[0].Status != 200 {
		t.Fatalf("cases = %+v", cases)
	}
	req, err := cases[0].Request()
	if err != nil {
		t.Fatal(err)
	}
	if got := req.URL.EscapedPath(); got != "/v1/items/a%20b%2Fc" {
		t.Errorf("escaped path = %q (double escaped or unescaped)", got)
	}
	if req.URL.Path != "/v1/items/a b/c" {
		t.Errorf("decoded path = %q", req.URL.Path)
	}
	write(t, dir, "nope.x.json", `{}`)
	if _, err := conformance.Cases(doc, dir); err == nil || !strings.Contains(err.Error(), "unknown operation") {
		t.Errorf("unknown operation file: %v", err)
	}
}

func TestLoadRefusesURLsAndPathsOutsideTheDirectory(t *testing.T) {
	dir := t.TempDir()
	for name, ref := range map[string]string{"url.yaml": "http://127.0.0.1:1/c.yaml#/x", "up.yaml": "../outside.yaml#/x"} {
		body := "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    A: {$ref: '" + ref + "'}\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := conformance.Load(filepath.Join(dir, name))
		if err == nil {
			t.Errorf("%s loaded", name)
		} else if m := err.Error(); !strings.Contains(m, "not a local file") && !strings.Contains(m, "leaves the contract directory") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

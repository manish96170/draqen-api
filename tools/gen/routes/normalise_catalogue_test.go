package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/manish96170/draqen-api/tools/contract/merge"
)

const catalogueDoc = `openapi: 3.1.0
info: {title: m, version: 0.0.0}
servers: [{url: /v1}]
paths:
  /things:
    get:
      operationId: listThings
      tags: [t]
      x-permissions: [thing.read]
      x-entitlement: null
      x-draqen-paginated: true
      x-draqen-filter: ThingFilter
      responses: {"200": {description: ok}}
`

func TestCatalogueAgreesWithGenerator(t *testing.T) {
	doc := catalogueDoc
	p := &Problems{}
	if es := parseDoc("t.yaml", []byte(doc), "/v1", p); len(es) != 1 || len(p.Errors) > 0 {
		t.Fatalf("generator rejects the fixture: %v", p.Errors)
	}
	dir := t.TempDir()
	base := "openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\nservers: [{url: /v1}]\npaths: {}\n"
	for n, c := range map[string]string{"_base.yaml": base, "common.yaml": "openapi: 3.1.0\ninfo: {title: c, version: 1.0.0}\npaths: {}\n", "things.yaml": doc} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := merge.Render(dir)
	if err != nil {
		t.Fatal(err)
	}
	var cat struct {
		Operations []struct {
			ID        string `json:"operation_id"`
			Paginated bool   `json:"paginated"`
			Filter    string `json:"filter"`
		} `json:"operations"`
	}
	if err := json.Unmarshal(out[merge.FileOperations], &cat); err != nil {
		t.Fatal(err)
	}
	if len(cat.Operations) != 1 || !cat.Operations[0].Paginated || cat.Operations[0].Filter != "ThingFilter" {
		t.Errorf("catalogue: %+v", cat.Operations)
	}
}

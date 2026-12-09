package contract

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const base = "https://contract.test/"

func schemaCompiler(t *testing.T) *jsonschema.Compiler {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	for _, f := range []string{"common.yaml", integrationsFile} {
		raw, err := json.Marshal(load(t, f))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.AddResource(base+f, doc); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func escapeSeg(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}

// exampleSchema locates the schema that example "<operationId>.<request|response-NNN>[.<label>].json" must satisfy.
func exampleSchema(t *testing.T, file string) string {
	t.Helper()
	parts := strings.Split(strings.TrimSuffix(filepath.Base(file), ".json"), ".")
	if len(parts) < 2 {
		t.Fatalf("%s: want <operationId>.<request|response-NNN>[.<label>].json", file)
	}
	for _, o := range integrationOps(t) {
		if o.id != parts[0] {
			continue
		}
		loc := []string{"paths", escapeSeg(o.path), o.method}
		if parts[1] == "request" {
			loc = append(loc, "requestBody")
		} else if code, ok := strings.CutPrefix(parts[1], "response-"); ok {
			loc = append(loc, "responses", code)
		} else {
			t.Fatalf("%s: unknown kind %q", file, parts[1])
		}
		loc = append(loc, "content", "application~1json", "schema")
		for i, s := range loc {
			loc[i] = url.PathEscape(s)
		}
		return base + integrationsFile + "#/" + strings.Join(loc, "/")
	}
	t.Fatalf("%s: no operation %q", file, parts[0])
	return ""
}

func readJSON(t *testing.T, file string) any {
	t.Helper()
	f, err := os.Open(filepath.Clean(file))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	v, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return v
}

func TestIntegrationExamplesValidate(t *testing.T) {
	files, _ := filepath.Glob("examples/integrations/*.json")
	if len(files) < 30 {
		t.Fatalf("examples = %d", len(files))
	}
	c := schemaCompiler(t)
	for _, f := range files {
		sch, err := c.Compile(exampleSchema(t, f))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if err := sch.Validate(readJSON(t, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

func TestIntegrationExampleValidationIsReal(t *testing.T) {
	c := schemaCompiler(t)
	f := "examples/integrations/connectIntegration.request.token.json"
	sch, err := c.Compile(exampleSchema(t, f))
	if err != nil {
		t.Fatal(err)
	}
	doc := readJSON(t, f).(map[string]any)
	delete(doc, "name")
	if sch.Validate(doc) == nil {
		t.Error("a connect request without name must be refused")
	}
	doc["name"], doc["auth_method"] = "x", "ftp"
	if sch.Validate(doc) == nil {
		t.Error("an unknown auth_method must be refused")
	}
}

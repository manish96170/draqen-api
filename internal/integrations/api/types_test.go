package integrationsapi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const contractDir = "../../../contract/"

func loadYAML(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(contractDir + "integrations.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func at(t *testing.T, doc any, ptr string) map[string]any {
	t.Helper()
	cur := doc
	for _, seg := range strings.Split(ptr, "/") {
		seg = strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		m, _ := cur.(map[string]any)
		if cur = m[seg]; cur == nil {
			t.Fatalf("pointer %s: %q not found", ptr, seg)
		}
	}
	return cur.(map[string]any)
}

// shape collects the property names of a schema (through allOf and local $ref) and which of them are required.
func shape(t *testing.T, doc map[string]any, s map[string]any, props map[string]bool) {
	t.Helper()
	if ref, ok := s["$ref"].(string); ok {
		shape(t, doc, at(t, doc, strings.TrimPrefix(ref, "#/")), props)
	}
	all, _ := s["allOf"].([]any)
	for _, sub := range all {
		shape(t, doc, sub.(map[string]any), props)
	}
	p, _ := s["properties"].(map[string]any)
	for name := range p {
		if _, seen := props[name]; !seen {
			props[name] = false
		}
	}
	req, _ := s["required"].([]any)
	for _, r := range req {
		props[r.(string)] = true
	}
}

func goFields(rt reflect.Type, out map[string]bool) {
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		if f.Anonymous {
			goFields(f.Type, out)
			continue
		}
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		out[name] = !strings.Contains(opts, "omitempty")
	}
}

func TestDTOsMatchTheContract(t *testing.T) {
	doc := loadYAML(t)
	for ptr, rt := range schemaTypes {
		if rt.Kind() != reflect.Struct || strings.Contains(rt.Name(), "[") {
			continue
		}
		want, got := map[string]bool{}, map[string]bool{}
		shape(t, doc, at(t, doc, ptr), want)
		goFields(rt, got)
		if !reflect.DeepEqual(want, got) {
			t.Errorf("%s (%s): contract fields/required %v, Go %v", rt.Name(), ptr, sorted(want), sorted(got))
		}
	}
}

func sorted(m map[string]bool) []string {
	var out []string
	for k, req := range m {
		if req {
			k += "*"
		}
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// exampleType resolves the Go type an example decodes into: the schema of its operation body, or the schema it references.
func exampleType(t *testing.T, doc map[string]any, file string) (reflect.Type, bool) {
	t.Helper()
	parts := strings.Split(strings.TrimSuffix(filepath.Base(file), ".json"), ".")
	paths := doc["paths"].(map[string]any)
	for p, item := range paths {
		for m, raw := range item.(map[string]any) {
			op, _ := raw.(map[string]any)
			if op["operationId"] != parts[0] {
				continue
			}
			ptr := "paths/" + strings.ReplaceAll(strings.ReplaceAll(p, "~", "~0"), "/", "~1") + "/" + m
			if parts[1] == "request" {
				ptr += "/requestBody"
			} else {
				ptr += "/responses/" + strings.TrimPrefix(parts[1], "response-")
			}
			ptr += "/content/application~1json/schema"
			if ref, ok := at(t, doc, ptr)["$ref"].(string); ok {
				ptr = strings.TrimPrefix(ref, "#/")
			}
			rt, ok := schemaTypes[ptr]
			return rt, ok
		}
	}
	t.Fatalf("%s: no operation", file)
	return nil, false
}

func TestExamplesDecodeStrictlyIntoDTOs(t *testing.T) {
	doc := loadYAML(t)
	files, _ := filepath.Glob(contractDir + "examples/integrations/*.json")
	typed := 0
	for _, f := range files {
		rt, ok := exampleType(t, doc, f)
		if !ok {
			continue
		}
		raw, err := os.ReadFile(filepath.Clean(f))
		if err != nil {
			t.Fatal(err)
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		v := reflect.New(rt)
		if err := dec.Decode(v.Interface()); err != nil {
			t.Errorf("%s -> %s: %v", filepath.Base(f), rt.Name(), err)
		}
		typed++
	}
	if typed < 25 {
		t.Fatalf("only %d examples map to a DTO", typed)
	}
}

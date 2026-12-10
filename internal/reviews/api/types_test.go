package reviewsapi

import (
	"net/http"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func loadYAML(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile("../../../contract/reviews.yaml")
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
		switch c := cur.(type) {
		case map[string]any:
			cur = c[seg]
		case []any:
			cur = c[int(seg[0]-'0')]
		}
		if cur == nil {
			t.Fatalf("pointer %s: %q not found", ptr, seg)
		}
	}
	return cur.(map[string]any)
}

// shape collects the property names of a schema (through allOf and local $ref) and which of them are required.
func shape(t *testing.T, doc map[string]any, s map[string]any, props map[string]bool) {
	t.Helper()
	if ref, ok := s["$ref"].(string); ok && strings.HasPrefix(ref, "#/") {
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

func TestEverySchemaHasATypeOrIsListed(t *testing.T) {
	doc := loadYAML(t)
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	skip := map[string]bool{"ReviewMode": true, "GroupBy": true, "FileCategory": true, "DiffEvent": true, "ReviewPreferencesPatch": true}
	var missing []string
	for name := range schemas {
		if _, ok := schemaTypes["components/schemas/"+name]; !ok && !skip[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("schemas without a Go type: %v", missing)
	}
}

func TestProblemCodesAreEnumerated(t *testing.T) {
	if len(ProblemStatus) != 11 {
		t.Fatalf("problem codes = %d, want 11", len(ProblemStatus))
	}
	if ProblemStatus[CodeDiffTooLarge] != http.StatusRequestEntityTooLarge || ProblemStatus[CodeProviderUnavailable] != http.StatusBadGateway {
		t.Error("status mapping changed")
	}
}

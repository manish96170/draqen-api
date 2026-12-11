package contract

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestFilterAstSchemaFileIsValidJSON(t *testing.T) {
	for _, f := range []string{"schemas/filter-ast.v1.json", "conformance/query/tokens.json", "conformance/query/registry.fixture.json"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := json.Unmarshal(b, &v); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// The 04 9.7 example (issues) validates against filter-ast.v1.json, and a bad comparator does not.
func TestFilterAstSchemaValidatesTheDataModelExample(t *testing.T) {
	c := jsonschema.NewCompiler()
	f, err := os.Open("schemas/filter-ast.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AddResource("https://contract.test/filter-ast.v1.json", doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile("https://contract.test/filter-ast.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		`{"and":[{"assignee":{"id":{"eq":"me"}}},{"state":{"type":{"in":["started","unstarted"]}}},{"or":[{"priority":{"lte":2,"neq":0}},{"due_date":{"lte":"P1W"}}]},{"labels":{"none":{"name":{"eq":"wontfix"}}}}]}`: true,
		`{}`:                             true,
		`{"priority":{"between":[1,2]}}`: false,
		`{"and":"x"}`:                    false,
	}
	for src, ok := range cases {
		v, err := jsonschema.UnmarshalJSON(strings.NewReader(src))
		if err != nil {
			t.Fatal(err)
		}
		if got := sch.Validate(v) == nil; got != ok {
			t.Errorf("%s: valid=%v, want %v", src, got, ok)
		}
	}
}

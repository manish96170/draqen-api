package contract

import (
	"os"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func compileTemplate(t *testing.T, name string, doc any) *jsonschema.Schema {
	t.Helper()
	c := jsonschema.NewCompiler()
	if err := c.AddResource("https://contract.test/"+name, doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile("https://contract.test/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return sch
}

func compileOpenAPITemplate(t *testing.T) *jsonschema.Schema {
	t.Helper()
	fragment := load(t, projectsFragment)
	schemas := fragment["components"].(map[string]any)["schemas"].(map[string]any)
	status := schemas["ProjectTemplateDefinition"].(map[string]any)["properties"].(map[string]any)["project"].(map[string]any)["properties"].(map[string]any)["status"].(map[string]any)
	if status["$ref"] != "#/components/schemas/ProjectStatus" {
		t.Fatalf("template status = %v, want a $ref to ProjectStatus", status)
	}
	if _, ok := schemas["ProjectStatus"]; !ok {
		t.Fatal("ProjectStatus is not defined")
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("https://contract.test/openapi.json", fragment); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile("https://contract.test/openapi.json#/components/schemas/ProjectTemplateDefinition")
	if err != nil {
		t.Fatal(err)
	}
	return sch
}

// The OpenAPI ProjectTemplateDefinition and contract/schemas/project-template.v1.json accept and reject the same boundary values.
func TestProjectTemplateOpenAPIMatchesStandaloneSchema(t *testing.T) {
	f, err := os.Open("schemas/project-template.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	jdoc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatal(err)
	}
	standalone := compileTemplate(t, "standalone.json", jdoc)

	openapi := compileOpenAPITemplate(t)

	long := func(n int) string { return strings.Repeat("a", n) }
	cases := []string{
		`{"v":1}`,
		`{"v":1,"milestones":[{"name":"` + long(120) + `"}]}`,
		`{"v":1,"milestones":[{"name":"` + long(121) + `"}]}`,
		`{"v":1,"milestones":[{"name":""}]}`,
		`{"v":1,"milestones":[{"name":"a","offset_days":3651}]}`,
		`{"v":1,"issues":[{"title":""}]}`,
		`{"v":1,"issues":[{"title":"` + long(255) + `"}]}`,
		`{"v":1,"issues":[{"title":"` + long(256) + `"}]}`,
		`{"v":1,"issues":[{"title":"a","estimate":-1}]}`,
		`{"v":1,"issues":[{"title":"a","estimate":0}]}`,
		`{"v":1,"project":{"summary":"` + long(256) + `"}}`,
		`{"v":1,"project":{"status":"done"}}`,
		`{"v":1,"project":{"label_names":[""]}}`,
		`{"v":1,"project":{"label_names":["` + long(61) + `"]}}`,
		`{"v":1,"role_defaults":[{"field_key":"","user_ids":[]}]}`,
		`{"v":1,"documents":[{"template_key":"k","title":""}]}`,
		`{"v":1,"update_reminder":{"enabled":true,"cadence_days":91}}`,
		`{"v":1,"unknown":1}`,
		`{"v":1,"milestones":[{"name":"a","extra":1}]}`,
	}
	for _, src := range cases {
		v, err := jsonschema.UnmarshalJSON(strings.NewReader(src))
		if err != nil {
			t.Fatal(err)
		}
		a, b := standalone.Validate(v) == nil, openapi.Validate(v) == nil
		if a != b {
			t.Errorf("%.80s: standalone valid=%v, openapi valid=%v", src, a, b)
		}
	}
}

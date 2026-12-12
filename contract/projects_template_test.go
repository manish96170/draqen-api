package contract

import (
	"os"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestProjectTemplateSchemaValidatesTheDataModelExample(t *testing.T) {
	c := jsonschema.NewCompiler()
	f, err := os.Open("schemas/project-template.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AddResource("https://contract.test/project-template.v1.json", doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile("https://contract.test/project-template.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		`{"v":1,"project":{"status":"planned","priority":3,"summary":"","description_json":null,"label_names":["Customer"],"visibility":"internal"},"milestones":[{"name":"Design","offset_days":14},{"name":"Beta","offset_days":60}],"issues":[{"title":"Kickoff","issue_type_key":"task","milestone":"Design","labels":[],"estimate":2}],"role_defaults":[{"field_key":"dev_lead","user_ids":[]}],"documents":[{"template_key":"spec","title":"Spec"}],"update_reminder":{"enabled":false,"cadence_days":14}}`: true,
		`{"v":1}`:                             true,
		`{}`:                                  false,
		`{"v":2}`:                             false,
		`{"v":1,"project":{"status":"done"}}`: false,
		`{"v":1,"milestones":[{"offset_days":-1}]}`:  false,
		`{"v":1,"update_reminder":{"enabled":true}}`: false,
		`{"v":1,"unknown":true}`:                     false,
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

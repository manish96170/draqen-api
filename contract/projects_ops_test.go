package contract

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const projectsFragment = "projects.yaml"

func projectsOps(t *testing.T) []opRef {
	t.Helper()
	var out []opRef
	for p, item := range load(t, projectsFragment)["paths"].(map[string]any) {
		for _, m := range httpMethods {
			if op, ok := item.(map[string]any)[m].(map[string]any); ok {
				id, _ := op["operationId"].(string)
				out = append(out, opRef{p, m, id, op})
			}
		}
	}
	if len(out) != 45 {
		t.Fatalf("%s operations = %d, want 45 (F10 section 4: 47 in the doc minus getProjectRoleDefaults and putProjectRoleDefaults, owned by fields.yaml)", projectsFragment, len(out))
	}
	return out
}

func TestProjectsRedefinesNoSharedComponent(t *testing.T) {
	doc := load(t, projectsFragment)
	comps, _ := doc["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	for _, name := range []string{"Problem", "PageInfo", "Ok", "RichText", "Status", "Health", "Template", "TemplateWrite", "Member", "RoleDefaults"} {
		if _, bad := schemas[name]; bad {
			t.Errorf("schema %s is owned elsewhere: use the reference or the renamed component", name)
		}
	}
	for _, kind := range []string{"securitySchemes", "responses"} {
		if _, bad := comps[kind]; bad {
			t.Errorf("%s belong to _base.yaml and common.yaml", kind)
		}
	}
	if doc["x-draqen-stability"] != "designed" {
		t.Error("x-draqen-stability must be designed until the handlers exist")
	}
}

func TestProjectsOperationsCarryTheExtensions(t *testing.T) {
	seen := map[string]bool{}
	for _, o := range projectsOps(t) {
		where := o.method + " " + o.path
		if o.id == "" || seen[o.id] {
			t.Errorf("%s: operationId %q missing or duplicate", where, o.id)
		}
		seen[o.id] = true
		if strings.HasPrefix(o.path, "/v1") {
			t.Errorf("%s: paths are relative to the /v1 server", where)
		}
		for _, old := range []string{"x-atom", "x-condition", "x-permission", "x-rate-cost", "x-rate-limit", "x-rate-limit-cost"} {
			if _, bad := o.op[old]; bad {
				t.Errorf("%s: legacy or unknown extension %s", where, old)
			}
		}
		checkPermsMode(t, where, o)
		perms, _ := o.op["x-permissions"].([]any)
		for _, p := range perms {
			if !catalogHas(t, "permissions.merged.yaml", p.(string)) {
				t.Errorf("%s: atom %v is not in the permission catalogue", where, p)
			}
		}
		if s, ok := o.op["x-entitlement"].(string); !ok || !catalogHas(t, "permissions.merged.yaml", s) {
			t.Errorf("%s: x-entitlement = %v", where, o.op["x-entitlement"])
		}
		if _, ok := o.op["x-cost"].(map[string]any)["base"]; !ok {
			t.Errorf("%s: x-cost.base missing", where)
		}
		if o.op["tags"] == nil || o.op["security"] != nil {
			t.Errorf("%s: tags are required and fragment security belongs to _base.yaml", where)
		}
		resp, _ := o.op["responses"].(map[string]any)
		want := []string{"401", "403", "429"}
		if strings.Contains(o.path, "{") {
			want = append(want, "404")
		}
		if o.method != "get" {
			want = append(want, "409", "422")
		}
		for _, c := range want {
			if _, ok := resp[c]; !ok {
				t.Errorf("%s: no %s error reference", where, c)
			}
		}
		for code, r := range resp {
			if ref, _ := r.(map[string]any)["$ref"].(string); strings.Contains(ref, "Problem") {
				t.Errorf("%s %s: local Problem response", where, code)
			}
		}
		if o.op["x-entitlement"] != "core" {
			if _, ok := resp["402"]; !ok {
				t.Errorf("%s: no 402 although a plan entitlement is set", where)
			}
		}
		if (o.method == "post" || o.method == "patch") && !hasIdempotencyKey(o.op) {
			t.Errorf("%s: no Idempotency-Key parameter", where)
		}
	}
}

// Reading of the multi-atom operations (PASTE-LOG/projects.md).
func TestProjectsMultiAtomModes(t *testing.T) {
	wants := map[string]struct {
		mode  string
		atoms []any
	}{
		"convertIssueToProject": {"all", []any{"issue.convert", "project.create", "issue.archive", "issue.read"}},
		"editProjectUpdate":     {"any", []any{"project.update.post", "project.update.manage"}},
		"deleteProjectUpdate":   {"any", []any{"project.update.post", "project.update.manage"}},
	}
	for _, o := range projectsOps(t) {
		perms, _ := o.op["x-permissions"].([]any)
		w, ok := wants[o.id]
		if len(perms) < 2 {
			if ok {
				t.Errorf("%s: expected a multi-atom operation", o.id)
			}
			continue
		}
		if !ok {
			t.Errorf("%s: multi-atom operation without a recorded reading", o.id)
			continue
		}
		if mode, _ := o.op["x-permissions-mode"].(string); mode != w.mode || !reflect.DeepEqual(perms, w.atoms) {
			t.Errorf("%s: %v mode %q, want %v mode %q", o.id, perms, mode, w.atoms, w.mode)
		}
	}
}

func TestProjectsRequestsAreBounded(t *testing.T) {
	schemas := load(t, projectsFragment)["components"].(map[string]any)["schemas"].(map[string]any)
	for _, name := range []string{"ProjectCreate", "ProjectPatch", "MilestoneWrite", "UpdateCreate", "DependencyCreate", "ResourceCreate", "ProjectLabelWrite", "ProjectTemplateWrite", "ProjectTemplateDefinition", "RoadmapShareCreate", "RoadmapExport"} {
		planningWalk(t, name, schemas[name])
	}
}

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

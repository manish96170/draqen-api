package contract

import (
	"regexp"
	"strings"
	"testing"
)

// F06-17: operations per fragment (workflow.yaml keeps 11 of 18: the lifecycle writes live in workflow-lifecycle.yaml (mounted); fields.yaml keeps 13 of 28: the definition operations live in fields-defs.yaml (F06-12, mounted) and the config operations in fields-matrix.yaml (F06-13, mounted)). workflow.yaml omits listIssueTypes, createIssueType, updateIssueType and archiveIssueType, which issues.yaml (F04-U01) already owns.
var f06Fragments = map[string]struct {
	count int
	tags  []string
}{
	"workflow.yaml": {11, []string{"issue-types", "workflows", "statuses", "team-workflow", "gates"}},
	"fields.yaml":   {13, []string{"fields", "field-configs", "field-jobs", "field-resolution", "role-defaults"}},
}

func f06Ops(t *testing.T, file string) []opRef {
	t.Helper()
	paths, _ := load(t, file)["paths"].(map[string]any)
	var out []opRef
	for p, item := range paths {
		for _, m := range httpMethods {
			if op, ok := item.(map[string]any)[m].(map[string]any); ok {
				id, _ := op["operationId"].(string)
				out = append(out, opRef{p, m, id, op})
			}
		}
	}
	if want := f06Fragments[file].count; len(out) != want {
		t.Fatalf("%s: operations = %d, want %d (F06 section 4.5)", file, len(out), want)
	}
	return out
}

func TestF06OperationsCarryTheExtensions(t *testing.T) {
	for file, frag := range f06Fragments {
		doc := load(t, file)
		if doc["x-draqen-stability"] != "designed" {
			t.Errorf("%s: no handler exists yet, root x-draqen-stability must be designed", file)
		}
		seen := map[string]bool{}
		for _, o := range f06Ops(t, file) {
			where := file + " " + o.method + " " + o.path
			if o.id == "" || seen[o.id] {
				t.Errorf("%s: operationId %q missing or duplicate", where, o.id)
			}
			seen[o.id] = true
			if strings.HasPrefix(o.path, "/v1") {
				t.Errorf("%s: paths are relative to the /v1 server", where)
			}
			if tags, _ := o.op["tags"].([]any); len(tags) != 1 || !contains(frag.tags, tags[0]) {
				t.Errorf("%s: tags = %v", where, o.op["tags"])
			}
			for k := range o.op {
				if k == "x-permission" || k == "x-draqen" || k == "x-rate-limit-cost" || strings.HasPrefix(k, "x-permissions-by") {
					t.Errorf("%s: non canonical extension %s", where, k)
				}
			}
			perms, _ := o.op["x-permissions"].([]any)
			mode, hasMode := o.op["x-permissions-mode"].(string)
			switch {
			case len(perms) == 1 && !hasMode:
			case len(perms) > 1 && (mode == "any" || mode == "all"):
			default:
				t.Errorf("%s: x-permissions = %v, mode %q: want one atom, or several atoms with x-permissions-mode any|all", where, perms, mode)
			}
			for _, p := range perms {
				if !catalogHas(t, "permissions.merged.yaml", p.(string)) {
					t.Errorf("%s: atom %v is not in the permission catalogue", where, p)
				}
			}
			ent, has := o.op["x-entitlement"]
			if s, isStr := ent.(string); !has || (ent != nil && (!isStr || !catalogHas(t, "permissions.merged.yaml", s))) {
				t.Errorf("%s: x-entitlement = %v", where, ent)
			}
			if _, ok := o.op["x-cost"].(map[string]any)["base"]; !ok {
				t.Errorf("%s: x-cost.base missing", where)
			}
		}
	}
}

func contains(list []string, v any) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

var f06Secret = regexp.MustCompile(`(?i)secret|token|password|private_key|key_hash`)

func TestF06SchemasCarryNoSecretAndUseHTTPS(t *testing.T) {
	for file := range f06Fragments {
		doc := load(t, file)
		schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
		for name, s := range schemas {
			props := map[string]any{}
			collectProps(s, props)
			for field := range props {
				if f06Secret.MatchString(field) {
					t.Errorf("%s: %s.%s looks like a secret and no *Created schema exists in F06", file, name, field)
				}
			}
		}
		var walk func(path string, v any)
		walk = func(path string, v any) {
			switch x := v.(type) {
			case map[string]any:
				if x["format"] == "uri" && x["pattern"] != "^https://" {
					t.Errorf("%s: uri field without the https pattern", path)
				}
				for k, c := range x {
					walk(path+"/"+k, c)
				}
			case []any:
				for _, c := range x {
					walk(path, c)
				}
			}
		}
		walk(file, doc)
	}
}

func TestF06FragmentsDoNotRedefineSharedPieces(t *testing.T) {
	for file := range f06Fragments {
		comps, _ := load(t, file)["components"].(map[string]any)
		if _, ok := comps["responses"]; ok {
			t.Errorf("%s: responses come from common.yaml", file)
		}
		params, _ := comps["parameters"].(map[string]any)
		for name := range params {
			switch name {
			case "First", "After", "OrderBy", "Filter", "Include", "Fields", "Count", "IncludeArchived", "IdempotencyKey", "WorkspaceHeader":
				t.Errorf("%s: parameter %s is owned by common.yaml", file, name)
			}
		}
	}
}

// A comma inside an unquoted flow description splits it into extra response keys (found by the OpenAPI lint on the 202 of putTeamIssueTypes).
func TestF06ResponsesHaveOnlyOpenAPIKeys(t *testing.T) {
	for file := range f06Fragments {
		for _, o := range f06Ops(t, file) {
			resp, _ := o.op["responses"].(map[string]any)
			for code, r := range resp {
				for k := range r.(map[string]any) {
					if k != "description" && k != "content" && k != "headers" && k != "$ref" {
						t.Errorf("%s %s %s %s: unexpected key %q", file, o.method, o.path, code, k)
					}
				}
			}
		}
	}
}

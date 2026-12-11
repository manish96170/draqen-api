package contract

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

const integrationsFile = "integrations.yaml"

var httpMethods = []string{"get", "post", "put", "patch", "delete"}

type opRef struct {
	path, method, id string
	op               map[string]any
}

func integrationOps(t *testing.T) []opRef {
	t.Helper()
	paths, _ := load(t, integrationsFile)["paths"].(map[string]any)
	var out []opRef
	for p, item := range paths {
		for _, m := range httpMethods {
			if op, ok := item.(map[string]any)[m].(map[string]any); ok {
				id, _ := op["operationId"].(string)
				out = append(out, opRef{p, m, id, op})
			}
		}
	}
	if len(out) != 40 {
		t.Fatalf("operations = %d, want 40 (F20 section 4)", len(out))
	}
	return out
}

func catalogHas(t *testing.T, file, key string) bool {
	t.Helper()
	b, err := os.ReadFile("../catalogs-snapshot/" + file)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(b), `"`+key+`"`)
}

func TestIntegrationsOperationsCarryTheExtensions(t *testing.T) {
	seen := map[string]bool{}
	for _, o := range integrationOps(t) {
		where := o.method + " " + o.path
		if o.id == "" || seen[o.id] {
			t.Errorf("%s: operationId %q missing or duplicate", where, o.id)
		}
		seen[o.id] = true
		if strings.HasPrefix(o.path, "/v1") {
			t.Errorf("%s: paths are relative to the /v1 server", where)
		}
		if tags, _ := o.op["tags"].([]any); len(tags) != 1 || tags[0] != "integrations" {
			t.Errorf("%s: tags = %v", where, o.op["tags"])
		}
		perms, _ := o.op["x-permissions"].([]any)
		auth, _ := o.op["x-auth"].(string)
		if (auth == "" && len(perms) == 0) || (auth == "signed" && len(perms) != 0) || (auth == "public" && (len(perms) != 1 || perms[0] != "none")) {
			t.Errorf("%s: x-auth %q with %d permissions", where, auth, len(perms))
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

var secretName = regexp.MustCompile(`(?i)secret|token|password|private_key|client_id`)

func collectNames(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		if props, ok := x["properties"].(map[string]any); ok {
			for k := range props {
				*out = append(*out, k)
			}
		}
		for _, c := range x {
			collectNames(c, out)
		}
	case []any:
		for _, c := range x {
			collectNames(c, out)
		}
	}
}

func TestIntegrationSchemaNeverCarriesSecrets(t *testing.T) {
	schemas := load(t, integrationsFile)["components"].(map[string]any)["schemas"].(map[string]any)
	var names []string
	collectNames(schemas["Integration"], &names)
	for _, n := range names {
		if secretName.MatchString(n) && n != "secret_expires_at" {
			t.Errorf("Integration exposes %q", n)
		}
	}
	for _, name := range []string{"ConnectRequest", "RotateRequest"} {
		props := schemas[name].(map[string]any)["properties"].(map[string]any)
		for _, f := range []string{"token", "oauth_app"} {
			if p, ok := props[f].(map[string]any); ok && p["writeOnly"] != true {
				t.Errorf("%s.%s must be writeOnly", name, f)
			}
		}
	}
}

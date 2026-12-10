package contract

import (
	"regexp"
	"strings"
	"testing"
)

const identityFile = "identity.yaml"

func identityOps(t *testing.T) []opRef {
	t.Helper()
	paths, _ := load(t, identityFile)["paths"].(map[string]any)
	var out []opRef
	for p, item := range paths {
		for _, m := range httpMethods {
			if op, ok := item.(map[string]any)[m].(map[string]any); ok {
				id, _ := op["operationId"].(string)
				out = append(out, opRef{p, m, id, op})
			}
		}
	}
	if len(out) != 88 {
		t.Fatalf("operations = %d, want 88 (F02 section 4.3)", len(out))
	}
	return out
}

func TestIdentityOperationsCarryTheExtensions(t *testing.T) {
	seen := map[string]bool{}
	for _, o := range identityOps(t) {
		where := o.method + " " + o.path
		if o.id == "" || seen[o.id] {
			t.Errorf("%s: operationId %q missing or duplicate", where, o.id)
		}
		seen[o.id] = true
		if strings.HasPrefix(o.path, "/v1") {
			t.Errorf("%s: paths are relative to the /v1 server", where)
		}
		if _, old := o.op["x-draqen"]; old {
			t.Errorf("%s: legacy x-draqen map", where)
		}
		perms, _ := o.op["x-permissions"].([]any)
		if len(perms) != 1 {
			t.Errorf("%s: x-permissions = %v, want exactly the first atom", where, perms)
		}
		for _, p := range perms {
			if s := p.(string); s != "none" && s != "authenticated" && !catalogHas(t, "permissions.merged.yaml", s) {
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
		resp, _ := o.op["responses"].(map[string]any)
		if _, ok := resp["422"]; !ok {
			t.Errorf("%s: no 422 error reference", where)
		}
	}
}

var secretField = regexp.MustCompile(`(?i)secret|token|password|private_key|key_hash`)

// A secret appears only in a reveal-once *Created schema, read-only; no request schema carries one.
func TestIdentitySchemasNeverExposeSecrets(t *testing.T) {
	schemas := load(t, identityFile)["components"].(map[string]any)["schemas"].(map[string]any)
	for name, s := range schemas {
		if sm, ok := s.(map[string]any); !ok || (sm["type"] == nil && sm["allOf"] == nil && sm["oneOf"] == nil && sm["enum"] == nil) {
			t.Errorf("schema %s has no type", name)
		}
		props := map[string]any{}
		collectProps(s, props)
		for field, p := range props {
			if !secretField.MatchString(field) {
				continue
			}
			pm, _ := p.(map[string]any)
			if !strings.HasSuffix(name, "Created") || pm["readOnly"] != true {
				t.Errorf("%s.%s looks like a secret outside a *Created schema or not readOnly", name, field)
			}
		}
	}
	for _, o := range identityOps(t) {
		if o.id == "startViewAs" && o.op["x-reveal-once"] != true {
			t.Error("startViewAs returns a token and must be x-reveal-once")
		}
	}
}

func collectProps(v any, out map[string]any) {
	switch x := v.(type) {
	case map[string]any:
		if props, ok := x["properties"].(map[string]any); ok {
			for k, p := range props {
				out[k] = p
			}
		}
		for _, c := range x {
			collectProps(c, out)
		}
	case []any:
		for _, c := range x {
			collectProps(c, out)
		}
	}
}

func TestIdentityUrlFieldsRequireHTTPS(t *testing.T) {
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
			for i, c := range x {
				walk(path+"/"+string(rune('0'+i%10)), c)
			}
		}
	}
	walk("identity.yaml", load(t, identityFile))
}

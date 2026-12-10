package contract

import (
	"regexp"
	"strings"
	"testing"
)

func kbOps(t *testing.T, file string, want int) []opRef {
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
	if len(out) != want {
		t.Fatalf("%s operations = %d, want %d (F13 section 4)", file, len(out), want)
	}
	return out
}

func TestKbOperationsCarryTheExtensions(t *testing.T) {
	seen := map[string]bool{}
	for _, o := range kbOps(t, "kb.yaml", 44) {
		where := o.method + " " + o.path
		if o.id == "" || seen[o.id] {
			t.Errorf("%s: operationId %q missing or duplicate", where, o.id)
		}
		seen[o.id] = true
		if strings.HasPrefix(o.path, "/v1") {
			t.Errorf("%s: paths are relative to the /v1 server", where)
		}
		for _, old := range []string{"x-permission", "x-rate-cost", "x-rate-limit", "x-rate-limit-cost"} {
			if _, bad := o.op[old]; bad {
				t.Errorf("%s: legacy extension %s", where, old)
			}
		}
		perms, _ := o.op["x-permissions"].([]any)
		if len(perms) != 1 {
			t.Errorf("%s: x-permissions = %v, want exactly the first atom", where, perms)
		}
		for _, p := range perms {
			if s := p.(string); !strings.HasPrefix(s, "kb.") || !catalogHas(t, "permissions.merged.yaml", s) {
				t.Errorf("%s: atom %v is not a kb atom of the permission catalogue", where, p)
			}
		}
		if s, ok := o.op["x-entitlement"].(string); !ok || !catalogHas(t, "permissions.merged.yaml", s) {
			t.Errorf("%s: x-entitlement = %v", where, o.op["x-entitlement"])
		}
		if _, ok := o.op["x-cost"].(map[string]any)["base"]; !ok {
			t.Errorf("%s: x-cost.base missing", where)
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
		if _, ok := resp["402"]; !ok {
			t.Errorf("%s: no 402 although x-entitlement is set", where)
		}
		if o.method == "post" || o.method == "patch" {
			found := false
			params, _ := o.op["parameters"].([]any)
			for _, p := range params {
				if m, _ := p.(map[string]any); m["$ref"] == "common.yaml#/components/parameters/IdempotencyKey" {
					found = true
				}
			}
			if !found {
				t.Errorf("%s: no Idempotency-Key parameter", where)
			}
		}
	}
}

func TestKbPublicOperationsAreUnauthenticated(t *testing.T) {
	for _, o := range kbOps(t, "kb-public.yaml", 7) {
		where := o.method + " " + o.path
		if !strings.HasPrefix(o.path, "/public/v1/kb/") {
			t.Errorf("%s: public paths start with /public/v1/kb/", where)
		}
		if sec, ok := o.op["security"].([]any); !ok || len(sec) != 0 || o.op["x-auth"] != "public" {
			t.Errorf("%s: want security [] and x-auth public", where)
		}
		if perms, _ := o.op["x-permissions"].([]any); len(perms) != 1 || perms[0] != "none" {
			t.Errorf("%s: x-permissions = %v, want [none]", where, perms)
		}
		if _, has := o.op["x-entitlement"]; !has || o.op["x-entitlement"] != nil {
			t.Errorf("%s: x-entitlement = %v, want null", where, o.op["x-entitlement"])
		}
		if o.method == "post" && o.op["x-idempotent"] != false {
			t.Errorf("%s: a public write has no principal to scope an Idempotency-Key: x-idempotent false", where)
		}
	}
	item := load(t, "kb-public.yaml")["paths"].(map[string]any)["/public/v1/kb/site"].(map[string]any)
	if _, ok := item["servers"].([]any); !ok {
		t.Error("public path items name the public origin in servers")
	}
}

var kbSecretField = regexp.MustCompile(`(?i)secret|token|password|private_key|key_hash`)

// F13 carries no secret: the DNS records of the domain check are public values.
func TestKbSchemasNeverExposeSecrets(t *testing.T) {
	for _, f := range []string{"kb.yaml", "kb-public.yaml"} {
		comps, _ := load(t, f)["components"].(map[string]any)
		schemas, _ := comps["schemas"].(map[string]any)
		if len(schemas) == 0 {
			t.Fatalf("%s: no schemas", f)
		}
		for name, s := range schemas {
			props := map[string]any{}
			collectProps(s, props)
			for field := range props {
				if kbSecretField.MatchString(field) {
					t.Errorf("%s: %s.%s looks like a secret", f, name, field)
				}
			}
		}
	}
}

func TestKbUrlFieldsRequireHTTPSAndRichTextIsBounded(t *testing.T) {
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			if x["format"] == "uri" && (x["pattern"] != "^https://" || x["maxLength"] == nil) {
				t.Errorf("%s: uri field without the https pattern and a length bound", path)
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
	for _, f := range []string{"kb.yaml", "kb-public.yaml"} {
		walk(f, load(t, f))
	}
	schemas := load(t, "kb.yaml")["components"].(map[string]any)["schemas"].(map[string]any)
	rt := schemas["KbRichText"].(map[string]any)["properties"].(map[string]any)
	for _, f := range []string{"text", "markdown"} {
		if rt[f].(map[string]any)["maxLength"] == nil {
			t.Errorf("KbRichText.%s has no maxLength", f)
		}
	}
}

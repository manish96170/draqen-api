package contract

import (
	"strings"
	"testing"
)

func slaOps(t *testing.T, want int) []opRef {
	t.Helper()
	paths, _ := load(t, "sla.yaml")["paths"].(map[string]any)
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
		t.Fatalf("sla.yaml operations = %d, want %d (F15 section 4)", len(out), want)
	}
	return out
}

func TestSlaOperationsCarryTheExtensions(t *testing.T) {
	seen := map[string]bool{}
	for _, o := range slaOps(t, 38) {
		where := o.method + " " + o.path
		if o.id == "" || seen[o.id] {
			t.Errorf("%s: operationId %q missing or duplicate", where, o.id)
		}
		seen[o.id] = true
		if strings.HasPrefix(o.path, "/v1") {
			t.Errorf("%s: paths are relative to the /v1 server", where)
		}
		for _, old := range []string{"x-permission", "x-rate-cost", "x-rate-limit", "x-rate-limit-cost", "x-limit"} {
			if _, bad := o.op[old]; bad {
				t.Errorf("%s: legacy or unknown extension %s", where, old)
			}
		}
		if tags, _ := o.op["tags"].([]any); len(tags) != 1 || !strings.HasPrefix(tags[0].(string), "sla-") {
			t.Errorf("%s: tags = %v", where, o.op["tags"])
		}
		perms, _ := o.op["x-permissions"].([]any)
		if len(perms) != 1 {
			t.Errorf("%s: x-permissions = %v, want exactly the first atom", where, perms)
		}
		for _, p := range perms {
			if s := p.(string); !strings.HasPrefix(s, "sla.") || !catalogHas(t, "permissions.merged.yaml", s) {
				t.Errorf("%s: atom %v is not an sla atom of the permission catalogue", where, p)
			}
		}
		if o.op["x-entitlement"] != "sla" || !catalogHas(t, "permissions.merged.yaml", "sla") {
			t.Errorf("%s: x-entitlement = %v, want sla", where, o.op["x-entitlement"])
		}
		if _, ok := o.op["x-cost"].(map[string]any)["base"]; !ok {
			t.Errorf("%s: x-cost.base missing", where)
		}
		checkSlaResponses(t, where, o)
		if (o.method == "post" || o.method == "patch" || o.method == "put") && !hasIdempotencyKey(o.op) {
			t.Errorf("%s: no Idempotency-Key parameter", where)
		}
		if o.method == "put" && o.op["x-idempotent"] != true {
			t.Errorf("%s: a PUT is not idempotent by default in the generator: x-idempotent true", where)
		}
	}
}

func checkSlaResponses(t *testing.T, where string, o opRef) {
	t.Helper()
	resp, _ := o.op["responses"].(map[string]any)
	want := []string{"401", "402", "403", "429"}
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
}

func TestSlaOverrideIsAuditedAtSecurityLevel(t *testing.T) {
	for _, o := range slaOps(t, 38) {
		if o.id == "overrideIssueSla" {
			if o.op["x-audit"] != "security" {
				t.Errorf("overrideIssueSla x-audit = %v, want security (F15 section 4, atom sla.override)", o.op["x-audit"])
			}
			return
		}
	}
	t.Error("overrideIssueSla not found")
}

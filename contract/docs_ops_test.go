package contract

import (
	"strings"
	"testing"
)

func docsOps(t *testing.T, want int) []opRef {
	t.Helper()
	paths, _ := load(t, "docs.yaml")["paths"].(map[string]any)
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
		t.Fatalf("docs.yaml operations = %d, want %d (F12 section 4.3)", len(out), want)
	}
	return out
}

func TestDocsOperationsCarryTheExtensions(t *testing.T) {
	seen := map[string]bool{}
	for _, o := range docsOps(t, 46) {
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
		if tags, _ := o.op["tags"].([]any); len(tags) != 1 || !strings.HasPrefix(tags[0].(string), "docs-") {
			t.Errorf("%s: tags = %v", where, o.op["tags"])
		}
		perms, _ := o.op["x-permissions"].([]any)
		if len(perms) != 1 {
			t.Errorf("%s: x-permissions = %v, want exactly the first atom", where, perms)
		}
		for _, p := range perms {
			if s := p.(string); !catalogHas(t, "permissions.merged.yaml", s) {
				t.Errorf("%s: atom %v is not in the permission catalogue", where, p)
			}
		}
		if ent, ok := o.op["x-entitlement"].(string); ok && !catalogHas(t, "permissions.merged.yaml", ent) {
			t.Errorf("%s: entitlement %v is not in the catalogue", where, ent)
		}
		if _, ok := o.op["x-cost"].(map[string]any)["base"]; !ok {
			t.Errorf("%s: x-cost.base missing", where)
		}
		checkDocsResponses(t, where, o)
		if (o.method == "post" || o.method == "patch" || o.method == "put") && !hasIdempotencyKey(o.op) && o.op["x-idempotent"] != false && o.id != "renewEditLock" {
			t.Errorf("%s: no Idempotency-Key parameter", where)
		}
		if o.method == "put" && o.op["x-idempotent"] != true && o.id != "renewEditLock" {
			t.Errorf("%s: a PUT is not idempotent by default in the generator: x-idempotent true", where)
		}
	}
}

func checkDocsResponses(t *testing.T, where string, o opRef) {
	t.Helper()
	resp, _ := o.op["responses"].(map[string]any)
	want := []string{"401", "403", "429"}
	if strings.Contains(o.path, "{") {
		want = append(want, "404")
	}
	if o.op["requestBody"] != nil {
		want = append(want, "400", "422")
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

// The share link is the one operation that mints a bearer value: reveal-once, claim-only idempotency, audited at the security level.
func TestDocsShareLinkIsRevealOnce(t *testing.T) {
	for _, o := range docsOps(t, 46) {
		switch o.id {
		case "createDocumentShareLink":
			if o.op["x-reveal-once"] != true || o.op["x-idempotent"] != "claim-only" || o.op["x-audit"] != "security" {
				t.Errorf("createDocumentShareLink: reveal-once %v, idempotent %v, audit %v", o.op["x-reveal-once"], o.op["x-idempotent"], o.op["x-audit"])
			}
			if o.op["x-entitlement"] != "share_links" {
				t.Errorf("createDocumentShareLink: x-entitlement = %v, want share_links", o.op["x-entitlement"])
			}
		case "revokeDocumentShareLink":
			if o.op["x-audit"] != "security" {
				t.Errorf("revokeDocumentShareLink: x-audit = %v, want security", o.op["x-audit"])
			}
		}
	}
}

package contract

import (
	"strings"
	"testing"
)

const billingFile = "billing.yaml"

func billingOps(t *testing.T) []opRef {
	t.Helper()
	paths, _ := load(t, billingFile)["paths"].(map[string]any)
	var out []opRef
	for p, item := range paths {
		for _, m := range httpMethods {
			if op, ok := item.(map[string]any)[m].(map[string]any); ok {
				id, _ := op["operationId"].(string)
				out = append(out, opRef{p, m, id, op})
			}
		}
	}
	if len(out) != 45 {
		t.Fatalf("billing.yaml operations = %d, want 45 (F25 section 4.2)", len(out))
	}
	return out
}

func TestBillingOperationsCarryTheExtensions(t *testing.T) {
	seen := map[string]bool{}
	for _, o := range billingOps(t) {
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
		if o.op["x-auth"] != "signed" {
			checkPermsMode(t, where, o)
		}
		perms, _ := o.op["x-permissions"].([]any)
		for _, p := range perms {
			if s := p.(string); s != "authenticated" && !catalogHas(t, "permissions.merged.yaml", s) {
				t.Errorf("%s: atom %q is not in the permission catalogue", where, s)
			}
		}
		ent, has := o.op["x-entitlement"]
		if s, ok := ent.(string); !has || (ent != nil && (!ok || !catalogHas(t, "permissions.merged.yaml", s))) {
			t.Errorf("%s: x-entitlement %v missing or not in the catalogue", where, ent)
		}
		want := 5
		if o.method == "get" || o.id == "receiveBillingWebhook" {
			want = 1
		}
		if base, _ := o.op["x-cost"].(map[string]any)["base"].(int); base != want {
			t.Errorf("%s: x-cost.base = %v, want %d (F25 4.1: 1 per read, 5 per write, the webhook route 1)", where, base, want)
		}
		checkBillingResponses(t, where, o)
	}
}

func checkBillingResponses(t *testing.T, where string, o opRef) {
	t.Helper()
	resp, _ := o.op["responses"].(map[string]any)
	if o.op["x-auth"] == "signed" {
		return
	}
	want := []string{"401", "403", "429"}
	if strings.Contains(o.path, "{") {
		want = append(want, "404")
	}
	if o.method != "get" && o.op["x-idempotent"] != true {
		t.Errorf("%s: a write must carry x-idempotent: true", where)
	}
	if o.method != "get" && !hasIdempotencyKey(o.op) {
		t.Errorf("%s: no Idempotency-Key parameter", where)
	}
	for _, c := range want {
		if _, ok := resp[c]; !ok {
			t.Errorf("%s: no %s response", where, c)
		}
	}
}

func TestBillingInstanceOperationsAreInstanceRealm(t *testing.T) {
	for _, o := range billingOps(t) {
		inst := strings.HasPrefix(o.path, "/instance/")
		if inst != (o.op["x-auth"] == "instance") && o.op["x-auth"] != "signed" {
			t.Errorf("%s %s: x-auth = %v, want instance exactly on /instance routes", o.method, o.path, o.op["x-auth"])
		}
	}
}

func TestBillingWebhookIsSignedAndUnauthenticated(t *testing.T) {
	for _, o := range billingOps(t) {
		if o.id != "receiveBillingWebhook" {
			continue
		}
		sec, has := o.op["security"].([]any)
		perms, _ := o.op["x-permissions"].([]any)
		if o.op["x-auth"] != "signed" || !has || len(sec) != 0 || len(perms) != 0 {
			t.Errorf("receiveBillingWebhook must be x-auth signed, security [] and no atoms: %v", o.op)
		}
		return
	}
	t.Error("receiveBillingWebhook not found")
}

func TestBillingMoneyWritesAreAuditedAtSecurityLevel(t *testing.T) {
	for _, o := range billingOps(t) {
		perms, _ := o.op["x-permissions"].([]any)
		if len(perms) == 1 && perms[0] == "billing.manage" && o.op["x-audit"] != "security" {
			t.Errorf("%s: billing.manage writes are audited at security level (catalogue audit), x-audit = %v", o.id, o.op["x-audit"])
		}
	}
}

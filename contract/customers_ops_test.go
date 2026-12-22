package contract

import (
	"strings"
	"testing"
)

const customersFile = "customers.yaml"

func customersOps(t *testing.T) []opRef {
	t.Helper()
	paths, _ := load(t, customersFile)["paths"].(map[string]any)
	var out []opRef
	for p, item := range paths {
		for _, m := range httpMethods {
			if op, ok := item.(map[string]any)[m].(map[string]any); ok {
				id, _ := op["operationId"].(string)
				out = append(out, opRef{p, m, id, op})
			}
		}
	}
	if len(out) != 67 {
		t.Fatalf("operations = %d, want 67 (F14 section 4.3)", len(out))
	}
	return out
}

func TestCustomersOperationsCarryTheExtensions(t *testing.T) {
	staff := map[string]bool{"customers": true, "customer-requests": true}
	shell := map[string]bool{"customer-admin": true, "customer-shell": true}
	seen := map[string]bool{}
	for _, o := range customersOps(t) {
		where := o.method + " " + o.path
		if o.id == "" || seen[o.id] {
			t.Errorf("%s: operationId %q missing or duplicate", where, o.id)
		}
		seen[o.id] = true
		if strings.HasPrefix(o.path, "/v1") {
			t.Errorf("%s: paths are relative to the /v1 server", where)
		}
		for _, bad := range []string{"x-permission", "x-rate-cost", "x-rate-limit", "x-source"} {
			if _, has := o.op[bad]; has {
				t.Errorf("%s: %s is not a canonical extension", where, bad)
			}
		}
		tags, _ := o.op["tags"].([]any)
		if len(tags) != 1 || (!staff[tags[0].(string)] && !shell[tags[0].(string)]) {
			t.Errorf("%s: tags = %v", where, o.op["tags"])
			continue
		}
		checkPermsMode(t, where, o)
		perms, _ := o.op["x-permissions"].([]any)
		for _, p := range perms {
			s := p.(string)
			if (!strings.HasPrefix(s, "customer") && s != "issue.read" && s != "issue.create" && s != "issue.update" && s != "project.read") || !catalogHas(t, "permissions.merged.yaml", s) {
				t.Errorf("%s: atom %q is not an atom of the permission catalogue", where, s)
			}
		}
		checkEntitlement(t, where, o, staff[tags[0].(string)])
		if _, ok := o.op["x-cost"].(map[string]any)["base"]; !ok {
			t.Errorf("%s: x-cost.base missing", where)
		}
		checkErrorRefs(t, where, o)
	}
}

func checkEntitlement(t *testing.T, where string, o opRef, isStaff bool) {
	t.Helper()
	ent, has := o.op["x-entitlement"]
	if !has {
		t.Errorf("%s: x-entitlement missing", where)
	}
	if isStaff && ent != "customers" {
		t.Errorf("%s: staff operation without entitlement customers: %v", where, ent)
	}
	if s, ok := ent.(string); ok && !catalogHas(t, "permissions.merged.yaml", s) {
		t.Errorf("%s: entitlement %q is not in the catalogue", where, s)
	}
}

func checkErrorRefs(t *testing.T, where string, o opRef) {
	t.Helper()
	resp, _ := o.op["responses"].(map[string]any)
	want := []string{"401", "403", "422", "429"}
	if strings.Contains(o.path, "{") {
		want = append(want, "404")
	}
	if o.method != "get" {
		want = append(want, "409")
	}
	if o.op["x-entitlement"] == "customers" {
		want = append(want, "402")
	}
	for _, c := range want {
		r, _ := resp[c].(map[string]any)
		if ref, _ := r["$ref"].(string); !strings.HasPrefix(ref, "common.yaml#/components/responses/") {
			t.Errorf("%s: response %s is not a shared common.yaml response", where, c)
		}
	}
	if _, bad := resp["default"]; bad {
		t.Errorf("%s: a local default Problem response survived", where)
	}
	if (o.method == "post" || o.method == "patch") && !strings.Contains(refsOf(o.op["parameters"]), "IdempotencyKey") {
		t.Errorf("%s: Idempotency-Key parameter missing", where)
	}
}

func TestProjectLinkOperationsDocumentTheirErrors(t *testing.T) {
	want := map[string][]string{
		"linkCustomerProject":   {"project_link_limit", "customers.error.project_link_limit", "500", "409"},
		"unlinkCustomerProject": {"not linked", "identical 404", "project.read"},
	}
	found := 0
	for _, o := range customersOps(t) {
		words, ok := want[o.id]
		if !ok {
			continue
		}
		found++
		desc, _ := o.op["description"].(string)
		for _, w := range words {
			if !strings.Contains(desc, w) {
				t.Errorf("%s: description does not mention %q", o.id, w)
			}
		}
	}
	if found != len(want) {
		t.Errorf("found %d of %d operations", found, len(want))
	}
}

func TestNoteBodiesAreEnvelopeTyped(t *testing.T) {
	schemas := customersSchemas(t)
	for _, c := range []struct{ name, text string }{{"NoteBody", "text"}, {"NoteWriteBody", ""}} {
		props, _ := schemas[c.name].(map[string]any)["properties"].(map[string]any)
		j, _ := props["json"].(map[string]any)
		if j["$ref"] != "issue-detail.yaml#/components/schemas/RichTextDoc" {
			t.Errorf("%s.json = %v", c.name, j)
		}
		if _, has := props["text"]; has != (c.text != "") {
			t.Errorf("%s text presence = %v", c.name, has)
		}
	}
	for name, field := range map[string]string{"Note": "body", "NoteWrite": "body"} {
		props, _ := schemas[name].(map[string]any)["properties"].(map[string]any)
		b, _ := props[field].(map[string]any)
		if ref, _ := b["$ref"].(string); !strings.HasPrefix(ref, "#/components/schemas/Note") {
			t.Errorf("%s.body = %v", name, b)
		}
	}
}

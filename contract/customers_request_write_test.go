package contract

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// R6: the 201/200 bodies of createCustomerRequest, updateCustomerRequest and restore are RequestWriteEnvelope: the full request only for a reader, else the minimal
// request (id and version required; every other field optional, absent not null).
func TestRequestWritesReturnTheWriteResult(t *testing.T) {
	schemas := customersSchemas(t)
	res, _ := schemas["RequestWriteResult"].(map[string]any)
	if res == nil {
		t.Fatal("RequestWriteResult missing")
	}
	req, _ := res["required"].([]any)
	if len(req) != 2 {
		t.Errorf("required %v, want id and version only", req)
	}
	props, _ := res["properties"].(map[string]any)
	for _, k := range []string{"id", "version", "customer_id", "source", "state", "body", "title", "linked_issues", "created_by", "created_at"} {
		if props[k] == nil {
			t.Errorf("property %s missing", k)
		}
	}
	if schemas["RequestWriteEnvelope"] == nil {
		t.Fatal("RequestWriteEnvelope missing")
	}
	paths, _ := load(t, customersFile)["paths"].(map[string]any)
	for _, c := range []struct{ path, method, code string }{{"/customer-requests", "post", "201"}, {"/customer-requests/{request_id}", "patch", "200"}} {
		op := paths[c.path].(map[string]any)[c.method].(map[string]any)
		sch := op["responses"].(map[string]any)[c.code].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		if sch["$ref"] != "#/components/schemas/RequestWriteEnvelope" {
			t.Errorf("%s %s %s: %v", c.method, c.path, c.code, sch)
		}
	}
}

// validate checks a serialized view against the REAL JSON schema of the contract (RequestWriteResult), not only its shape.
func TestRequestWriteViewsValidateAgainstTheSchema(t *testing.T) {
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	for _, f := range []string{"common.yaml", "issues.yaml", customersFile} {
		raw, err := json.Marshal(load(t, f))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.AddResource(base+f, doc); err != nil {
			t.Fatal(err)
		}
	}
	sch, err := c.Compile(base + customersFile + "#/components/schemas/RequestWriteResult")
	if err != nil {
		t.Fatal(err)
	}
	const id, cust, at = "6f9619ff-8b86-d011-b42d-00cf4fc964ff", "7f9619ff-8b86-d011-b42d-00cf4fc964ff", "2026-12-25T00:00:00Z"
	minimal := `{"id":"` + id + `","version":2,"customer_id":"` + cust + `","source":"manual","state":"open","created_at":"` + at + `"}`
	full := `{"id":"` + id + `","version":2,"customer_id":"` + cust + `","contact_id":null,"source":"manual","source_ref":null,"title":null,"body":{"json":{"type":"doc"},"text":"x"},` +
		`"state":"open","needs_priority":null,"linked_issues":[],"created_by":{"type":"user","id":"` + cust + `"},"created_at":"` + at + `"}`
	for name, raw := range map[string]string{"minimal": minimal, "full": full} {
		v, err := jsonschema.UnmarshalJSON(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if err := sch.Validate(v); err != nil {
			t.Errorf("%s view does not validate: %v", name, err)
		}
	}
	for name, raw := range map[string]string{"no version": `{"id":"` + id + `"}`, "null body": `{"id":"` + id + `","version":1,"body":null}`, "bad id": `{"id":"x","version":1}`} {
		v, _ := jsonschema.UnmarshalJSON(strings.NewReader(raw))
		if sch.Validate(v) == nil {
			t.Errorf("%s: an invalid body validated", name)
		}
	}
}

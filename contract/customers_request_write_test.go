package contract

import "testing"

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

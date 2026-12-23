package contract

import "testing"

func TestRestoreKbArticleRequiresAPositiveExpectedVersion(t *testing.T) {
	var op map[string]any
	for _, o := range kbOps(t, "kb.yaml", 44) {
		if o.id == "restoreKbArticle" {
			op = o.op
		}
	}
	if op == nil {
		t.Fatal("restoreKbArticle is missing")
	}
	body, _ := op["requestBody"].(map[string]any)
	if body["required"] != true {
		t.Error("the restore request body is required")
	}
	schema := body["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	req, _ := schema["required"].([]any)
	if len(req) != 1 || req[0] != "expected_version" {
		t.Errorf("required = %v, want [expected_version] (slug stays optional)", req)
	}
	props := schema["properties"].(map[string]any)
	ev, _ := props["expected_version"].(map[string]any)
	if ev["type"] != "integer" || ev["minimum"] != 1 {
		t.Errorf("expected_version = %v, want integer with minimum 1", ev)
	}
	if _, ok := props["slug"]; !ok {
		t.Error("slug stays an optional property")
	}
	resp := op["responses"].(map[string]any)
	for _, c := range []string{"409", "422"} {
		if _, ok := resp[c]; !ok {
			t.Errorf("response %s is not documented", c)
		}
	}
}

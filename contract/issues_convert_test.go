package contract

import (
	"reflect"
	"testing"
)

func TestConvertIssueToProjectPin(t *testing.T) {
	doc := load(t, "issues.yaml")
	item, _ := doc["paths"].(map[string]any)["/issues/{ref}/convert-to-project"].(map[string]any)
	op, _ := item["post"].(map[string]any)
	if op == nil {
		t.Fatal("POST /issues/{ref}/convert-to-project missing from issues.yaml")
	}
	if op["operationId"] != "convertIssueToProject" {
		t.Errorf("operationId = %v", op["operationId"])
	}
	want := []any{"issue.convert", "project.create", "issue.archive", "issue.read"}
	if got, _ := op["x-permissions"].([]any); !reflect.DeepEqual(got, want) {
		t.Errorf("x-permissions = %v, want %v", got, want)
	}
	if op["x-permissions-mode"] != "all" {
		t.Errorf("x-permissions-mode = %v, want all", op["x-permissions-mode"])
	}
	if op["x-slice"] != "after" {
		t.Errorf("x-slice = %v, want after", op["x-slice"])
	}
	if op["x-entitlement"] != "core" {
		t.Errorf("x-entitlement = %v, want core", op["x-entitlement"])
	}
	if _, has := op["x-write-envelope"]; has {
		t.Error("x-write-envelope must stay unset: the response is the owner-specified envelope")
	}
	resps, _ := op["responses"].(map[string]any)
	r422, _ := resps["422"].(map[string]any)
	if r422["$ref"] != "common.yaml#/components/responses/ValidationFailed" {
		t.Errorf("422 = %v, want the generic ValidationFailed problem, not GateFailed only", r422["$ref"])
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	res, _ := schemas["ConvertIssueToProjectResult"].(map[string]any)
	if res == nil {
		t.Fatal("schema ConvertIssueToProjectResult missing")
	}
	props, _ := res["properties"].(map[string]any)
	req, _ := res["required"].([]any)
	for _, f := range []string{"project", "moved_issue_ids", "closed_issue", "change_group_id"} {
		if _, ok := props[f]; !ok {
			t.Errorf("response field %s missing", f)
		}
		found := false
		for _, r := range req {
			found = found || r == f
		}
		if !found {
			t.Errorf("response field %s not required", f)
		}
	}
}

package contract

import (
	"strings"
	"testing"
)

func TestSetKbArticleScopesRequiresAPositiveExpectedVersion(t *testing.T) {
	doc := load(t, "kb.yaml")
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	found := false
	for _, o := range kbOps(t, "kb.yaml", 44) {
		if o.id != "setKbArticleScopes" {
			continue
		}
		found = true
		body, _ := o.op["requestBody"].(map[string]any)
		ref, _ := body["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)["$ref"].(string)
		if ref != "#/components/schemas/KbArticleScopesPut" {
			t.Fatalf("request schema = %q", ref)
		}
	}
	cat := false
	for _, o := range kbOps(t, "kb.yaml", 44) {
		if o.id != "setKbCategoryScopes" {
			continue
		}
		cat = true
		body, _ := o.op["requestBody"].(map[string]any)
		ref, _ := body["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)["$ref"].(string)
		if ref != "#/components/schemas/KbScopesPut" {
			t.Errorf("the category operation must keep KbScopesPut, has %q", ref)
		}
		if d, _ := o.op["description"].(string); !strings.Contains(d, "kb.scopes_need_customers_audience") || !strings.Contains(d, "kb.scope_unknown") {
			t.Errorf("the category operation must name its 422 codes: %q", d)
		}
	}
	if !cat {
		t.Error("setKbCategoryScopes is missing from kb.yaml")
	}
	if !found {
		t.Fatal("setKbArticleScopes is missing from kb.yaml")
	}
	s := schemas["KbArticleScopesPut"].(map[string]any)
	req := map[string]bool{}
	for _, r := range s["required"].([]any) {
		req[r.(string)] = true
	}
	if !req["scopes"] || !req["expected_version"] {
		t.Errorf("required = %v", req)
	}
	if ev := s["properties"].(map[string]any)["expected_version"].(map[string]any); ev["minimum"] != 1 {
		t.Errorf("expected_version = %v", ev)
	}
}

func TestKbCategoryScopesBodyKeepsExpectedVersionOptional(t *testing.T) {
	doc := load(t, "kb.yaml")
	s := doc["components"].(map[string]any)["schemas"].(map[string]any)["KbScopesPut"].(map[string]any)
	for _, r := range s["required"].([]any) {
		if r == "expected_version" {
			t.Fatal("expected_version must stay optional on the category body")
		}
	}
}

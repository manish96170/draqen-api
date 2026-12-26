package contract

import "testing"

func TestKbReviewAndPublishWritersRequireAPositiveExpectedVersion(t *testing.T) {
	want := map[string]bool{"submitKbArticleForReview": true, "reviewKbArticle": true, "publishKbArticle": true, "unpublishKbArticle": true, "archiveKbArticle": true, "markKbArticleReviewed": true}
	for _, o := range kbOps(t, "kb.yaml", 44) {
		if !want[o.id] {
			continue
		}
		delete(want, o.id)
		body, _ := o.op["requestBody"].(map[string]any)
		if body["required"] != true {
			t.Errorf("%s: the request body is required", o.id)
			continue
		}
		schema := body["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		found := false
		for _, r := range schema["required"].([]any) {
			found = found || r == "expected_version"
		}
		if !found {
			t.Errorf("%s: expected_version is not required", o.id)
		}
		ev := schema["properties"].(map[string]any)["expected_version"].(map[string]any)
		if ev["minimum"] != 1 {
			t.Errorf("%s: expected_version = %v, want minimum 1", o.id, ev)
		}
	}
	for id := range want {
		t.Errorf("%s is missing from kb.yaml", id)
	}
}

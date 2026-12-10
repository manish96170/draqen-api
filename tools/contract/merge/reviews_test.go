package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// reviews.yaml (F29-U01) merges with the real shared components: 39 operations, all owned by module reviews, none redefining a shared one.
func TestReviewsFragment(t *testing.T) {
	out, err := Render("../../../contract")
	if err != nil {
		t.Fatal(err)
	}
	var ops struct {
		Operations []struct {
			ID     string `json:"operation_id"`
			Module string `json:"module"`
		} `json:"operations"`
	}
	if err := json.Unmarshal(out[FileOperations], &ops); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	count := 0
	for _, o := range ops.Operations {
		if prev, dup := seen[o.ID]; dup {
			t.Fatalf("operationId %s twice (%s, %s)", o.ID, prev, o.Module)
		}
		seen[o.ID] = o.Module
		if o.Module == "reviews" {
			count++
		}
	}
	for _, id := range []string{"listReviews", "getReviewFileDiff", "submitReview", "mergeReview", "generateReviewGuide", "listIssuePullRequests", "purgeReviewCache"} {
		if seen[id] != "reviews" {
			t.Errorf("%s: module %q", id, seen[id])
		}
	}
	if count != 39 {
		t.Errorf("reviews operations %d, want 39", count)
	}
	merged := string(out[FileOpenAPIYAML])
	if strings.Contains(merged, "common.yaml#") || strings.Contains(merged, "reviews.yaml#") {
		t.Error("a file reference survived the merge")
	}
}

package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// issue-views.yaml (F08-U01) merges with the real shared components: 9 operations owned by module issue-views.
// batchUpdateIssues and undoChange stay owned by issues.yaml and are not repeated.
func TestIssueViewsFragment(t *testing.T) {
	out := repoRender(t)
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
		if o.Module == "issue-views" || o.Module == "issue-views-display" {
			count++
		}
	}
	for _, id := range []string{"getTeamIssueTabs", "queryIssueView", "queryIssueViewGroupPage", "countIssueViews", "reorderIssues", "queryIssueViewInsights", "getViewMeDisplay", "putViewMeDisplay", "deleteViewMeDisplay"} {
		want := "issue-views"
		if strings.HasSuffix(id, "MeDisplay") {
			want = "issue-views-display" // F08-U22: built operations live in their own fragment (no designed marker)
		}
		if seen[id] != want {
			t.Errorf("%s: module %q, want %q", id, seen[id], want)
		}
	}
	if seen["batchUpdateIssues"] != "issues" || seen["undoChange"] != "issues" {
		t.Error("batchUpdateIssues and undoChange must stay in issues.yaml")
	}
	if count != 9 {
		t.Errorf("issue-views operations %d, want 9", count)
	}
	merged := string(out[FileOpenAPIYAML])
	if strings.Contains(merged, "common.yaml#") || strings.Contains(merged, "issue-views.yaml#") {
		t.Error("a file reference survived the merge")
	}
}

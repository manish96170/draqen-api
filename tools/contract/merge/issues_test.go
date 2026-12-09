package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// issues.yaml (F04-U01) merges with the real shared components: 50 operations, all owned by module issues, none redefining a shared one.
func TestIssuesFragment(t *testing.T) {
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
		if o.Module == "issues" {
			count++
		}
	}
	for _, id := range []string{"createIssue", "listIssues", "queryIssues", "batchUpdateIssues", "undoChange", "setIssueAssignees", "deleteIssue", "createTemplate", "updateLabel"} {
		if seen[id] != "issues" {
			t.Errorf("%s: module %q", id, seen[id])
		}
	}
	if count != 50 {
		t.Errorf("issues operations %d, want 50", count)
	}
	merged := string(out[FileOpenAPIYAML])
	if strings.Contains(merged, "common.yaml#") || strings.Contains(merged, "issues.yaml#") {
		t.Error("a file reference survived the merge")
	}
}

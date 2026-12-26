package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// workflow.yaml and fields.yaml (F06-17) merge with the real shared components and the other pasted fragments.
func TestWorkflowAndFieldsFragments(t *testing.T) {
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
	count := map[string]int{}
	for _, o := range ops.Operations {
		if prev, dup := seen[o.ID]; dup {
			t.Fatalf("operationId %s twice (%s, %s)", o.ID, prev, o.Module)
		}
		seen[o.ID] = o.Module
		count[o.Module]++
	}
	for id, module := range map[string]string{"patchWorkflowDraft": "workflow-lifecycle", "publishWorkflowDraft": "workflow-lifecycle", "restoreIssueType": "workflow", "listIssueTypes": "issues", "putTeamIssueTypes": "workflow"} {
		if seen[id] != module {
			t.Errorf("%s: module %q, want %q", id, seen[id], module)
		}
	}
	if count["workflow"] != 11 || count["fields"]+count["fields-defs"]+count["fields-matrix"] != 28 {
		t.Errorf("operations workflow %d (want 11), fields %d (want 28)", count["workflow"], count["fields"]+count["fields-defs"]+count["fields-matrix"])
	}
	merged := string(out[FileOpenAPIYAML])
	for _, f := range []string{"common.yaml#", "workflow.yaml#", "fields.yaml#", "issues.yaml#"} {
		if strings.Contains(merged, f) {
			t.Errorf("a file reference %s survived the merge", f)
		}
	}
}

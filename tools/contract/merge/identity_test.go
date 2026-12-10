package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// identity.yaml (F02-01) merges with the real shared components: 88 operations, all owned by module identity, none redefining a shared one.
func TestIdentityFragment(t *testing.T) {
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
		if o.Module == "identity" {
			count++
		}
	}
	for _, id := range []string{"listMembers", "createInvitations", "bulkInvite", "startViewAs", "publishRoles", "createIssueShare", "generateAccessReview"} {
		if seen[id] != "identity" {
			t.Errorf("%s: module %q", id, seen[id])
		}
	}
	if count != 88 {
		t.Errorf("identity operations %d, want 88", count)
	}
	merged := string(out[FileOpenAPIYAML])
	if strings.Contains(merged, "common.yaml#") || strings.Contains(merged, "identity.yaml#") {
		t.Error("a file reference survived the merge")
	}
}

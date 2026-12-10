package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// sla.yaml (F15-U18) merges with the real shared components: 38 operations, none redefining a shared component.
func TestSlaFragment(t *testing.T) {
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
		if o.Module == "sla" {
			count++
		}
	}
	for _, id := range []string{"listSlaPolicies", "publishSlaPolicyVersion", "previewSlaCalendar", "getSlaReportSummary", "getIssueSla", "overrideIssueSla"} {
		if seen[id] != "sla" {
			t.Errorf("%s: module %q, want sla", id, seen[id])
		}
	}
	if count != 38 {
		t.Errorf("sla operations %d, want 38", count)
	}
	merged := string(out[FileOpenAPIYAML])
	if strings.Contains(merged, "sla.yaml#") || strings.Contains(merged, "common.yaml#") {
		t.Error("a file reference survived the merge")
	}
	if !strings.Contains(merged, "/sla/policies/{policy_id}/versions") || !strings.Contains(merged, "/issues/{issue_id}/sla/override") {
		t.Error("the sla paths are missing from the merged file")
	}
}

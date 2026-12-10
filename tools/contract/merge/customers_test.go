package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// customers.yaml (F14-U-03) merges with the real shared components: 67 operations, all owned by module customers, none redefining a shared one.
func TestCustomersFragment(t *testing.T) {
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
		if o.Module == "customers" {
			count++
		}
	}
	for _, id := range []string{"listCustomers", "mergeCustomer", "batchUpsertCustomers", "recomputeHealth", "topRequested", "decideMyOrgPending", "getMyTicketForm"} {
		if seen[id] != "customers" {
			t.Errorf("%s: module %q", id, seen[id])
		}
	}
	if count != 67 {
		t.Errorf("customers operations %d, want 67", count)
	}
	merged := string(out[FileOpenAPIYAML])
	for _, ref := range []string{"common.yaml#", "customers.yaml#", "identity.yaml#", "issues.yaml#"} {
		if strings.Contains(merged, ref) {
			t.Errorf("a file reference survived the merge: %s", ref)
		}
	}
}

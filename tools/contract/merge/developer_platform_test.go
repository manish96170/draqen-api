package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// developer-platform.yaml (F28-U01) merges with the real shared components, and /version has one owner (platform.yaml).
func TestDeveloperPlatformFragment(t *testing.T) {
	out, err := Render("../../../contract")
	if err != nil {
		t.Fatal(err)
	}
	var ops struct {
		Operations []struct {
			ID       string `json:"operation_id"`
			Module   string `json:"module"`
			Path     string `json:"path"`
			Internal bool   `json:"internal"`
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
		if o.Module == "developer-platform" {
			count++
		}
	}
	for _, id := range []string{"getOpenApiDocument", "createExplorerToken", "getCapabilities", "getApiUsage", "getMcpSettings", "updateMcpSettings", "listMcpTools", "listMcpUsageLog", "mcpRpc", "mcpStreamNotSupported", "getOAuthProtectedResourceMetadata"} {
		if seen[id] != "developer-platform" {
			t.Errorf("%s: module %q", id, seen[id])
		}
	}
	if count != 11 || seen["getVersion"] != "platform" {
		t.Errorf("developer-platform operations %d, getVersion owner %q", count, seen["getVersion"])
	}
	merged := string(out[FileOpenAPIYAML])
	if strings.Contains(merged, "common.yaml#") || strings.Contains(merged, "developer-platform.yaml#") {
		t.Error("a file reference survived the merge")
	}
	if !strings.Contains(merged, "#/components/responses/EntitlementRequired") {
		t.Error("EntitlementRequired is not referenced in the merged file")
	}
}

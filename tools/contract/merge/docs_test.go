package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// docs.yaml (F12-U02) merges with the real shared components: 46 operations, none redefining a shared component.
func TestDocsFragment(t *testing.T) {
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
		if o.Module == "docs" {
			count++
		}
	}
	for _, id := range []string{"listDocuments", "getDocumentTree", "acquireEditLock", "previewDocumentMerge", "restoreDocumentVersion", "createDocumentShareLink"} {
		if seen[id] != "docs" {
			t.Errorf("%s: module %q, want docs", id, seen[id])
		}
	}
	if count != 46 {
		t.Errorf("docs operations %d, want 46", count)
	}
	merged := string(out[FileOpenAPIYAML])
	if strings.Contains(merged, "docs.yaml#") || strings.Contains(merged, "common.yaml#") {
		t.Error("a file reference survived the merge")
	}
	if !strings.Contains(merged, "/documents/{document_id}/edit-lock/requests/{request_id}/respond") || !strings.Contains(merged, "/doc-templates/{template_id}") {
		t.Error("the docs paths are missing from the merged file")
	}
}

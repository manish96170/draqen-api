package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// kb.yaml and kb-public.yaml (F13-KB-02) merge with the real shared components: 44 authenticated and 7 public operations, none redefining a shared component.
func TestKbFragments(t *testing.T) {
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
	count := map[string]int{}
	for _, o := range ops.Operations {
		if prev, dup := seen[o.ID]; dup {
			t.Fatalf("operationId %s twice (%s, %s)", o.ID, prev, o.Module)
		}
		seen[o.ID] = o.Module
		count[o.Module]++
	}
	for id, mod := range map[string]string{"listKbArticles": "kb", "publishKbArticle": "kb", "searchKb": "kb", "updateKbPublicSite": "kb", "publicKbSite": "kb-public", "publicKbEvents": "kb-public"} {
		if seen[id] != mod {
			t.Errorf("%s: module %q, want %q", id, seen[id], mod)
		}
	}
	if count["kb"] != 44 || count["kb-public"] != 7 {
		t.Errorf("kb operations %d (want 44), kb-public operations %d (want 7)", count["kb"], count["kb-public"])
	}
	merged := string(out[FileOpenAPIYAML])
	for _, ref := range []string{"common.yaml#", "kb.yaml#", "kb-public.yaml#"} {
		if strings.Contains(merged, ref) {
			t.Errorf("a file reference %s survived the merge", ref)
		}
	}
	if !strings.Contains(merged, "/public/v1/kb/site") {
		t.Error("the public site paths are missing from the merged file")
	}
}

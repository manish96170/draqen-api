package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// planning-cycles-releases.yaml (F11-19) merges with the real shared components: 33 operations, 27 owned by module planning-cycles-releases and the 6
// version operations built by F11-11 by module planning-versions (planning-versions.yaml, no designed marker).
func TestPlanningCyclesReleasesFragment(t *testing.T) {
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
		if o.Module == "planning-cycles-releases" || o.Module == "planning-versions" {
			count++
		}
	}
	for _, id := range []string{"listCycles", "completeCycle", "putCycleCapacity", "listVersions", "getPlanningVersion", "createRelease", "publishReleaseNotes"} {
		want := "planning-cycles-releases"
		if id == "listVersions" || id == "getPlanningVersion" {
			want = "planning-versions"
		}
		if seen[id] != want {
			t.Errorf("%s: module %q, want %q", id, seen[id], want)
		}
	}
	if count != 33 {
		t.Errorf("planning-cycles-releases operations %d, want 33", count)
	}
	if merged := string(out[FileOpenAPIYAML]); strings.Contains(merged, "planning-cycles-releases.yaml#") {
		t.Error("a file reference survived the merge")
	}
}

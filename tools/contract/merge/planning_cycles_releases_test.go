package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// planning-cycles-releases.yaml (F11-19) merges with the real shared components: 33 operations, 29 owned by module planning-cycles-releases and the 4
// cycle operations createCycle, getCycle, updateCycle and deleteCycle (listCycles waits for the cursor key) built by F11-02 by module planning-cycles (planning-cycles.yaml, no designed marker).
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
		if o.Module == "planning-cycles-releases" || o.Module == "planning-cycles" {
			count++
		}
	}
	for _, id := range []string{"listCycles", "getCycle", "createCycle", "completeCycle", "putCycleCapacity", "listVersions", "getPlanningVersion", "createRelease", "publishReleaseNotes"} {
		want := "planning-cycles-releases"
		if id == "getCycle" || id == "createCycle" {
			want = "planning-cycles"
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

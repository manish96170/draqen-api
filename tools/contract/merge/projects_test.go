package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// projects.yaml (F10-U-F10-02) merges with the real shared components: 45 operations owned by module projects.
func TestProjectsFragment(t *testing.T) {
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
		if o.Module == "projects" {
			count++
		}
	}
	if count != 45 {
		t.Errorf("projects operations %d, want 45", count)
	}
	for id, mod := range map[string]string{"listProjects": "projects", "getRoadmap": "projects", "getProjectRoleDefaults": "fields"} {
		if seen[id] != mod {
			t.Errorf("%s: module %q, want %q", id, seen[id], mod)
		}
	}
	if strings.Contains(string(out[FileOpenAPIYAML]), "projects.yaml#") {
		t.Error("a file reference projects.yaml# survived the merge")
	}
}

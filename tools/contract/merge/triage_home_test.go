package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// triage-home.yaml (F09-01) merges with the real shared components: 37 operations owned by module triage-home.
// listRecents and touchRecents of the source are left to views-search.yaml, which owns /me/recents.
func TestTriageHomeFragment(t *testing.T) {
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
		if o.Module == "triage-home" {
			count++
		}
	}
	for _, id := range []string{"listTriageQueue", "triageAccept", "triageBatch", "listMyIssues", "getHome", "getHomeData", "getNavigation",
		"putShellLayout", "putAdminHomeLayout", "listFavorites", "moveFavoriteFolder"} {
		if seen[id] != "triage-home" {
			t.Errorf("%s: module %q", id, seen[id])
		}
	}
	for _, id := range []string{"listRecents", "touchRecents"} {
		if seen[id] != "" {
			t.Errorf("%s belongs to views-search.yaml as listRecentItems and touchRecentItems", id)
		}
	}
	if count != 37 {
		t.Errorf("triage-home operations %d, want 37", count)
	}
	if merged := string(out[FileOpenAPIYAML]); strings.Contains(merged, "triage-home.yaml#") {
		t.Error("a file reference survived the merge")
	}
}

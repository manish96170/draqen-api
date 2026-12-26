package merge

import (
	"encoding/json"
	"strings"
	"testing"
)

// views-search.yaml (F07-U01) merges with the real shared components: 36 operations owned by module views-search,
// FilterAst comes from common.yaml and issue-views.yaml shares it.
func TestViewsSearchFragment(t *testing.T) {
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
		if o.Module == "views-search" || o.Module == "views-search-registry" || o.Module == "views-search-filters" {
			count++
		}
	}
	for _, id := range []string{"getFilterRegistry", "parseQuery", "validateFilter", "suggestFilterValues", "search", "commandMenuSearch", "listRecentSearches",
		"recordRecentSearch", "clearRecentSearches", "reindexSearch", "listRecentItems", "touchRecentItems", "listViews", "createView", "getView", "updateView",
		"deleteView", "restoreView", "runView", "listViewVersions", "restoreViewVersion", "listViewShares", "setViewShares", "listViewShareLinks",
		"createViewShareLink", "revokeViewShareLink", "getViewSubscription", "subscribeView", "unsubscribeView", "duplicateView", "setViewOwner",
		"moveView", "exportViewCsv", "pinView", "unpinView", "listMyViewSubscriptions"} {
		want := "views-search"
		if id == "getFilterRegistry" {
			want = "views-search-registry" // F07-U02: the built operation lives in its own fragment (no designed marker)
		}
		if id == "parseQuery" || id == "validateFilter" {
			want = "views-search-filters" // F07-U11: built, so split out like the registry operation
		}
		if seen[id] != want {
			t.Errorf("%s: module %q, want %q", id, seen[id], want)
		}
	}
	if count != 36 {
		t.Errorf("views-search operations %d, want 36", count)
	}
	merged := string(out[FileOpenAPIYAML])
	if strings.Contains(merged, "common.yaml#") || strings.Contains(merged, "views-search.yaml#") {
		t.Error("a file reference survived the merge")
	}
	if strings.Contains(merged, "IssueViewFilter") {
		t.Error("issue-views.yaml must use the shared FilterAst")
	}
}

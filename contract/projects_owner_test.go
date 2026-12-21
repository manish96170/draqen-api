package contract

import "testing"

// Owner answers of Dec 15 2026: B71-EXPORTIDEM1, B70-SHARETOKEN1, B62-ENV1, B69-CONVERT1.
func TestProjectsOwnerAnswers(t *testing.T) {
	ops := map[string]opRef{}
	for _, o := range projectsOps(t) {
		ops[o.id] = o
		if o.op["x-write-envelope"] != nil && o.id != "createRoadmapShare" {
			t.Errorf("%s: x-write-envelope is unset on non-issue resources (B62-ENV1)", o.id)
		}
	}
	if _, has := ops["convertIssueToProject"]; has {
		t.Error("convertIssueToProject moved to issues.yaml (B69-CONVERT1)")
	}
	exp := ops["exportRoadmap"].op
	if exp["x-idempotent"] != false || hasIdempotencyKey(exp) {
		t.Error("exportRoadmap: x-idempotent false and no Idempotency-Key parameter (B71-EXPORTIDEM1)")
	}
	share := ops["createRoadmapShare"].op
	if share["x-mints-secret"] != true || share["x-reveal-once"] != true || share["x-write-envelope"] != "bare" || share["x-audit"] != "security" {
		t.Error("createRoadmapShare: x-mints-secret, x-reveal-once, x-write-envelope bare, x-audit security (B70-SHARETOKEN1)")
	}
	if _, ok := share["responses"].(map[string]any)["403"]; !ok {
		t.Error("createRoadmapShare: a 403 response is required with x-mints-secret")
	}
	schemas := load(t, projectsFragment)["components"].(map[string]any)["schemas"].(map[string]any)
	for _, gone := range []string{"ProjectWrite", "Warning"} {
		if _, bad := schemas[gone]; bad {
			t.Errorf("schema %s is unused after B62-ENV1", gone)
		}
	}
	for _, id := range []string{"createProject", "updateProject", "archiveProject", "unarchiveProject", "restoreProject"} {
		for code, r := range ops[id].op["responses"].(map[string]any) {
			if code[0] != '2' {
				continue
			}
			ref := r.(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)["$ref"]
			if ref != "#/components/schemas/Project" {
				t.Errorf("%s %s: %v, want the bare Project", id, code, ref)
			}
		}
	}
}

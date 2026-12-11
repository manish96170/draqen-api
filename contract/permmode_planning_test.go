package contract

import (
	"reflect"
	"testing"
)

// The reading of each multi-atom operation of F11 (PASTE-LOG/planning-cycles-releases.md, owner decision A3).
func TestPlanningMultiAtomModes(t *testing.T) {
	wants := map[string][]any{
		"patchCycleReview":    {"cycle.review.edit", "doc.create"},
		"updateVersion":       {"version.manage", "release.manage"},
		"publishReleaseNotes": {"release.notes.publish", "doc.share_link.manage"},
	}
	for _, op := range planningOps(t) {
		id, _ := op["operationId"].(string)
		perms, _ := op["x-permissions"].([]any)
		if len(perms) < 2 {
			if _, ok := wants[id]; ok {
				t.Errorf("%s: want several atoms, got %v", id, perms)
			}
			continue
		}
		atoms, ok := wants[id]
		if !ok {
			t.Errorf("%s: multi-atom operation without a recorded reading", id)
			continue
		}
		if !reflect.DeepEqual(perms, atoms) {
			t.Errorf("%s: atoms %v, want %v", id, perms, atoms)
		}
		if mode, _ := op["x-permissions-mode"].(string); mode != "all" {
			t.Errorf("%s: mode %q, want all", id, mode)
		}
	}
}

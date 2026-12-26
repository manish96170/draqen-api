package entitlements_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/manish96170/draqen-api/internal/entitlements"
)

var opIDLine = regexp.MustCompile(`(?m)^\s+operationId:\s*(\S+)\s*$|^\s+x-entitlement:\s*(\S+)\s*$`)

// f06AllowedMarks are the x-entitlement marks that name an always-true key today ("operationId key"), found in any contract fragment of any
// lane. They are redundant but harmless. Dropped when lane A syncs the catalogue (F06-40 follow-up); each lane then drops its own marks.
// The list must shrink with them and never grow. The owning fragment is noted per row.
var f06AllowedMarks = []string{
	"patchWorkflowDraft workflow_custom",       // workflow-lifecycle.yaml (lane C)
	"listGateTypes gates",                      // workflow-lifecycle.yaml (lane C)
	"putStatusVisibility workflow_custom",      // workflow-visibility.yaml (lane C)
	"createWorkflow workflow_custom",           // workflow.yaml (lane C)
	"putTeamIssueTypes issue_types_custom",     // workflow.yaml (lane C)
	"createStatusDeletionPlan workflow_custom", // workflow.yaml (lane C)
	"createField custom_fields",                // fields-defs.yaml (lane C)
	"createIssueType issue_types_custom",       // issues.yaml (lane B)
}

func f06AlwaysTrueMarks(t *testing.T) []string {
	t.Helper()
	var found []string
	files, err := filepath.Glob("../../contract/*.yaml")
	if err != nil || len(files) < 20 {
		t.Fatalf("found %d contract fragments (%v), want every contract/*.yaml", len(files), err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		op := ""
		for _, m := range opIDLine.FindAllStringSubmatch(string(b), -1) {
			if m[1] != "" {
				op = m[1]
			} else if slices.Contains(entitlements.F06AlwaysTrueKeys, m[2]) {
				found = append(found, op+" "+m[2])
			}
		}
	}
	return found
}

// Ratchet: no new x-entitlement mark on an always-true key (Free has no caps on workflows, gates or custom fields), and the allow-list
// loses an entry as soon as its mark is dropped.
func TestF06EntitlementMarksRatchet(t *testing.T) {
	found := f06AlwaysTrueMarks(t)
	for _, m := range found {
		if !slices.Contains(f06AllowedMarks, m) {
			t.Errorf("new x-entitlement mark %q names a key that is true on every plan", m)
		}
	}
	for _, m := range f06AllowedMarks {
		if !slices.Contains(found, m) {
			t.Errorf("allow-listed mark %q no longer exists: remove it from f06AllowedMarks", m)
		}
	}
}

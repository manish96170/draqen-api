package entitlements_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/manish96170/draqen-api/internal/entitlements"
)

var (
	opIDLine    = regexp.MustCompile(`(?m)^\s+operationId:\s*(\S+)\s*$|^\s+x-entitlement:\s*(\S+)\s*$`)
	f06Fragment = []string{"workflow*.yaml", "fields*.yaml"}
)

// f06AllowedMarks are the x-entitlement marks that name an always-true key today ("operationId key"). They are redundant but harmless.
// Dropped when lane A syncs the catalogue (F06-40 follow-up); the list must shrink with them and never grow.
var f06AllowedMarks = []string{
	"patchWorkflowDraft workflow_custom",
	"listGateTypes gates",
	"putStatusVisibility workflow_custom",
	"createWorkflow workflow_custom",
	"putTeamIssueTypes issue_types_custom",
	"createStatusDeletionPlan workflow_custom",
	"createField custom_fields",
}

func f06AlwaysTrueMarks(t *testing.T) []string {
	t.Helper()
	var files, found []string
	for _, pat := range f06Fragment {
		m, _ := filepath.Glob("../../contract/" + pat)
		files = append(files, m...)
	}
	if len(files) < 4 {
		t.Fatalf("found %d F06 contract fragments, want at least 4", len(files))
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

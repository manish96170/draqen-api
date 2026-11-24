package main

import (
	"reflect"
	"testing"
	"time"
)

// Dependencies are read from compiler export data. The source importer is the reference: every corpus must give the same findings.
func TestImporterEquivalence(t *testing.T) {
	for _, root := range []string{"testdata/pos", "testdata/neg"} {
		fast := lines(t, root)
		t.Setenv("LINT_SOURCE_IMPORTER", "1")
		ref := lines(t, root)
		t.Setenv("LINT_SOURCE_IMPORTER", "")
		if !reflect.DeepEqual(fast, ref) {
			t.Fatalf("%s: export-data findings differ from source importer\nfast %q\nref  %q", root, fast, ref)
		}
	}
}

// TestRepoBudget keeps the lint fast on the real repository: it was once minutes because every import ran a go list subprocess.
func TestRepoBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("scans the whole repository")
	}
	start := time.Now()
	got := lines(t, "../../..")
	if len(got) != 0 {
		t.Fatalf("repository has findings: %q", got)
	}
	if d := time.Since(start); d > 60*time.Second {
		t.Fatalf("lint took %s, budget 60s", d)
	}
}

package main

import (
	"os"
	"reflect"
	"strconv"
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

// TestRepoBudget is opt-in (LINT_PERF_BUDGET=<seconds>): wall-clock limits depend on load and cache state, so they run in the
// dedicated performance job, not in the ordinary test run. Correctness on the repository is covered by the repo-clean test.
func TestRepoBudget(t *testing.T) {
	v := os.Getenv("LINT_PERF_BUDGET")
	if v == "" {
		t.Skip("set LINT_PERF_BUDGET=<seconds> in the performance job")
	}
	limit, err := strconv.Atoi(v)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	got := lines(t, "../../..")
	if len(got) != 0 {
		t.Fatalf("repository has findings: %q", got)
	}
	if d := time.Since(start); d > time.Duration(limit)*time.Second {
		t.Fatalf("lint took %s, budget %ds", d, limit)
	}
}

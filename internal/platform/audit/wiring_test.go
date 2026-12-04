package audit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// wiringFindings lists the non-test Go files of the tree that construct a scheduler (scheduler.New) without naming audit.Ticks. The scheduler and
// this package themselves are exempt. The hourly sealer of 06 12.1 exists only where a scheduler is built with these ticks.
func wiringFindings(t *testing.T, root string) (builds, missing []string) {
	t.Helper()
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		slash := filepath.ToSlash(p)
		if strings.Contains(slash, "internal/platform/scheduler/") || strings.Contains(slash, "internal/platform/audit/") {
			return nil
		}
		b, _ := os.ReadFile(p)
		if strings.Contains(string(b), "scheduler.New(") {
			builds = append(builds, slash)
			if !strings.Contains(string(b), "audit.Ticks(") {
				missing = append(missing, slash)
			}
		}
		return nil
	})
	return builds, missing
}

// Merge gate for the bootstrap units (U23/U24, batch 8): the day a non-test file builds a scheduler, it must pass audit.Ticks, or this fails. Today no
// file does, so the hourly sealer is not wired anywhere and the PR says so.
func TestEverySchedulerIsBuiltWithTheAuditTicks(t *testing.T) {
	if _, missing := wiringFindings(t, "../../.."); len(missing) > 0 {
		t.Fatalf("a scheduler is built without audit.Ticks: %v", missing)
	}
}

// The gate is not vacuous: on a tree that builds a scheduler it reports the file, and it is quiet when the ticks are passed.
func TestWiringGateSeesAScheduler(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "cmd", "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "cmd", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cmd", "a", "main.go"), []byte("package main\nvar _ = scheduler.New(d, ts...)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cmd", "b", "main.go"), []byte("package main\nvar _ = scheduler.New(d, audit.Ticks(s, a)...)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	builds, missing := wiringFindings(t, dir)
	if len(builds) != 2 || len(missing) != 1 || !strings.HasSuffix(missing[0], "cmd/a/main.go") {
		t.Fatalf("%v %v", builds, missing)
	}
}

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// copyRepo copies the module's source (with go.sum, so the dependencies resolve) to a disposable root.
func copyRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"internal", "go.mod", "go.sum"} {
		if out, err := exec.Command("cp", "-R", filepath.Join("../../..", d), root).CombinedOutput(); err != nil {
			t.Fatalf("copy: %v %s", err, out)
		}
	}
	return root
}

// mutate rewrites one file of the copy and restores it when the test ends.
func mutate(t *testing.T, root, rel, anchor, with string) {
	t.Helper()
	p := filepath.Join(root, rel)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), anchor) {
		t.Fatalf("anchor of %s moved: update the mutation", rel)
	}
	t.Cleanup(func() { _ = os.WriteFile(p, b, 0o644) })
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), anchor, with, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestMutationsOfRealCallers mutates the real events package: each mutation must produce the named finding.
// It analyses the whole module once per case (about two minutes under -race), so -short skips it; the
// platform-checks job runs it through `make lint-lockorder-full`.
func TestMutationsOfRealCallers(t *testing.T) {
	if testing.Short() {
		t.Skip("full-repo analysis per case: run by make lint-lockorder-full")
	}
	const seal, anchor = "internal/platform/events/seal.go", "\tid, err := syncid.NextSyncID(ctx, u.tx, 1)"
	const detached, call = "internal/platform/events/detached.go", "return Begin(c, tx, UnitOpts{}).Emit(c, ev)"
	cases := []struct{ name, rel, anchor, with, rule string }{
		{"seal before the audit of Emit", detached, call, "u := Begin(c, tx, UnitOpts{})\n\t\t\t_, _ = u.Seal(c)\n\t\t\treturn u.Emit(c, ev)", "after-sync"},
		{"audit after the allocation", seal, anchor, "\t_, _ = u.tx.Exec(ctx, \"SELECT ops.next_sync_id(1)\")\n\t_ = u.writeAudit(ctx, AuditRow{})\n" + anchor, "after-sync"},
		{"team counter after", seal, "\tif m := u.deps.Metrics; m != nil {", "\t_, _ = u.tx.Exec(ctx, \"UPDATE team_counters SET next_number = next_number + 1\")\n\tif m := u.deps.Metrics; m != nil {", "after-sync"},
		{"authz_version bump after", seal, "\tif m := u.deps.Metrics; m != nil {", "\t_, _ = u.tx.Exec(ctx, \"UPDATE workspaces SET authz_version = authz_version + 1\")\n\tif m := u.deps.Metrics; m != nil {", "after-sync"},
		{"domain row after", seal, "\tif m := u.deps.Metrics; m != nil {", "\t_, _ = u.tx.Exec(ctx, \"UPDATE comments SET body = 'x'\")\n\tif m := u.deps.Metrics; m != nil {", "after-sync"},
		{"allocation per row", seal, "\tif m := u.deps.Metrics; m != nil {", "\tfor range u.events {\n\t\t_, _ = syncid.NextSyncID(ctx, u.tx, 1)\n\t}\n\tif m := u.deps.Metrics; m != nil {", "second-allocation"},
	}
	root := copyRepo(t)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mutate(t, root, c.rel, c.anchor, c.with)
			out, err := run(root)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range out {
				if f.Rule == c.rule {
					return
				}
			}
			t.Fatalf("mutation survived: want %s, got %v", c.rule, out)
		})
	}
}

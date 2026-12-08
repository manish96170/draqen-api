package main

import (
	"os/exec"
	"strings"
	"testing"
)

func deps(t *testing.T, tags string) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-tags", tags, "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	return string(out)
}

// F28-U19 / B52-5: the default dq build has no pgx; the ops build keeps it for dq migrate.
func TestDefaultDqBuildHasNoDatabaseDriverAndOpsBuildKeepsIt(t *testing.T) {
	if d := deps(t, ""); strings.Contains(d, "jackc/pgx") || strings.Contains(d, "platform/migrate") {
		t.Fatal("the default dq build links the database driver")
	}
	if d := deps(t, "ops"); !strings.Contains(d, "jackc/pgx") || !strings.Contains(d, "platform/migrate") {
		t.Fatal("the ops build must keep dq migrate")
	}
}

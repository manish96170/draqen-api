package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMissingRootIsAnError(t *testing.T) {
	if _, _, err := gen(t, filepath.Join(t.TempDir(), "nope")); err == nil || !strings.Contains(err.Error(), "registry root") {
		t.Fatalf("missing root must fail: %v", err)
	}
	if _, _, err := gen(t, t.TempDir()); err == nil {
		t.Fatal("root without internal/ must fail")
	}
}

func TestUnreadableRegistryDirIsAnError(t *testing.T) {
	root := tree(t, map[string]string{"internal/a/registry/permissions.yaml": "permissions:\n  - atom: issue.create\n"})
	dir := filepath.Join(root, "internal/a/registry")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if _, _, err := gen(t, root); err == nil {
		t.Fatal("unreadable registry directory must fail")
	}
}

func TestGoSourcesInRegistryPackageAreIgnored(t *testing.T) {
	root := tree(t, map[string]string{"internal/rules/registry/actions.go": "package registry\n", "internal/rules/registry/sub/x.yaml": "x: 1\n"})
	if _, stdout, err := gen(t, root); err != nil || !strings.HasPrefix(stdout, "registries: 0 modules") {
		t.Fatalf("%q %v", stdout, err)
	}
}

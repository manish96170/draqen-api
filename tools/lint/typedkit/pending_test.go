package typedkit

import (
	"strings"
	"testing"
)

// An import of an ungenerated internal/gen package reports "run make gen-platform", whether the directory is empty or missing.
func TestUngeneratedImportNamesTheFix(t *testing.T) {
	for _, empty := range []bool{true, false} {
		root := t.TempDir()
		write(t, root, "go.mod", "module example.com/app\n\ngo 1.22\n")
		write(t, root, "internal/app/app.go", "package app\n\nimport _ \"example.com/app/internal/gen/cat\"\n")
		if empty {
			write(t, root, "internal/gen/cat/README.txt", "x\n")
		}
		_, err := Load(root, func(rel string) bool { return strings.HasPrefix(rel, "internal/app/") })
		if err == nil || !strings.Contains(err.Error(), "run make gen-platform") {
			t.Fatalf("empty=%v: want make gen-platform in the error, got %v", empty, err)
		}
	}
}

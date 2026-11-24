package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func depRoot(t *testing.T, cache, use string) string {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/app\n\ngo 1.22\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n")
	writeFile(t, root, "dep/go.mod", "module example.com/dep\n\ngo 1.22\n")
	writeFile(t, root, "dep/d.go", "package dep\n\ntype Cache = "+cache+"\n")
	writeFile(t, root, "internal/svc/svc.go", "package svc\n\nimport \"example.com/dep\"\n\nvar c dep.Cache\n"+use)
	return root
}

// A second module root in the same process must not see the first root's types.
func TestTwoModuleRootsKeepFindings(t *testing.T) {
	a := depRoot(t, "int", "")
	b := depRoot(t, "map[string]string", "\nfunc F(id string) { c[id] = \"secret\" }\n")
	if _, err := run(a); err != nil {
		t.Fatal(err)
	}
	if got := lines(t, b); len(got) == 0 || !strings.Contains(got[0], "key-origin") {
		t.Fatalf("expected key-origin finding in second root, got %q", got)
	}
}

func TestLoaderFailuresAreErrors(t *testing.T) {
	root := depRoot(t, "map[string]string", "")
	t.Run("invalid GOFLAGS", func(t *testing.T) {
		t.Setenv("GOFLAGS", "-not-a-real-flag")
		if _, err := run(root); err == nil {
			t.Fatal("run passed")
		}
	})
	t.Run("unusable GOCACHE", func(t *testing.T) {
		t.Setenv("GOCACHE", "/dev/null")
		if _, err := run(root); err == nil {
			t.Fatal("run passed")
		}
	})
	t.Run("dependency does not compile", func(t *testing.T) {
		writeFile(t, root, "dep/d.go", "package dep\n\ntype Cache = map[string]string\n\nvar _ = nope\n")
		if _, err := run(root); err == nil {
			t.Fatal("run passed")
		}
	})
}

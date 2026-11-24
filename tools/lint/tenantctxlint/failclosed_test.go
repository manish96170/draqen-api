package main

import (
	"os"
	"path/filepath"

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

func depRoot(t *testing.T, cache string) string {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/app\n\ngo 1.22\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n")
	writeFile(t, root, "dep/go.mod", "module example.com/dep\n\ngo 1.22\n")
	writeFile(t, root, "dep/d.go", "package dep\n\ntype Cache = "+cache+"\n")
	writeFile(t, root, "internal/svc/svc.go",
		"package svc\n\nimport \"example.com/dep\"\n\nvar c dep.Cache\n\nfunc F(id string) { c[id] = \"secret\" }\n")
	return root
}

func TestLoaderFailuresAreErrors(t *testing.T) {
	root := depRoot(t, "map[string]string")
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

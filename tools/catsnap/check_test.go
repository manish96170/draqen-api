package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckDetectsDisagreementOnly(t *testing.T) {
	root := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(root)
	os.MkdirAll(filepath.Join(dir, "tools"), 0o755)
	os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("a"), 0o644)
	h, _ := hashTree(dir)
	write := func() {
		b := []byte(`{"docs_commit":"c","files":{"a.yaml":"` + h["a.yaml"] + `"}}`)
		os.WriteFile(filepath.Join(dir, manifestName), b, 0o644)
	}
	write()
	if err := check(); err != nil {
		t.Fatalf("consistent snapshot rejected: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("b"), 0o644)
	if check() == nil {
		t.Error("changed file accepted")
	}
	os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(dir, "extra.md"), []byte("x"), 0o644)
	if check() == nil {
		t.Error("file missing from manifest accepted")
	}
	os.Remove(filepath.Join(dir, "extra.md"))
	os.Remove(filepath.Join(dir, "a.yaml"))
	if check() == nil {
		t.Error("missing file accepted")
	}
}

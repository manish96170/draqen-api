package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckFlagDetectsDrift(t *testing.T) {
	files := writeFiles(t, map[string]string{"a.yaml": frag("one", "/a")})
	out := filepath.Join(t.TempDir(), "routes_gen.go")
	null, _ := os.Open(os.DevNull)
	defer func() { _ = null.Close() }()
	if c := run([]string{"-in", files[0], "-out", out, "-check"}, null, null); c != 1 {
		t.Errorf("missing file must be stale, got %d", c)
	}
	if c := run([]string{"-in", files[0], "-out", out}, null, null); c != 0 {
		t.Fatalf("generate: %d", c)
	}
	if c := run([]string{"-in", files[0], "-out", out, "-check"}, null, null); c != 0 {
		t.Errorf("fresh file reported stale: %d", c)
	}
	if err := os.WriteFile(out, []byte("package gen\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := run([]string{"-in", files[0], "-out", out, "-check"}, null, null); c != 1 {
		t.Errorf("edited file must be stale: %d", c)
	}
}

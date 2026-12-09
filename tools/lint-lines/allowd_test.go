package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAllowReadsLaneFiles(t *testing.T) {
	root := t.TempDir()
	put := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("allow.txt", "a.go | reason: r | owner: o\n")
	put("allow.d/B.txt", "# lane B\nb.go | reason: r | owner: o\n")
	got, err := loadAllow(root, "allow.txt")
	if err != nil || len(got) != 2 || !got["a.go"] || !got["b.go"] {
		t.Fatalf("want both rows, got %v err=%v", got, err)
	}
	put("allow.d/C.txt", "c.go | no reason\n")
	if _, err := loadAllow(root, "allow.txt"); err == nil || !strings.Contains(err.Error(), "allow.d/C.txt:1") {
		t.Fatalf("a bad lane row must name its file, got %v", err)
	}
}

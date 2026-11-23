package lintkit

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGrowthGate(t *testing.T) {
	root := t.TempDir()
	write(t, root, "tools/lint/allow.baseline", "lint.allow 2\n")
	if err := CheckGrowth(root, "lint.allow", 2); err != nil {
		t.Fatalf("no growth must pass: %v", err)
	}
	if err := CheckGrowth(root, "lint.allow", 3); err == nil {
		t.Fatal("growth over the baseline must fail")
	}
	if err := CheckGrowth(root, "smallfiles.allow", 1); err == nil {
		t.Fatal("a list without a baseline entry may hold no rows")
	}
}

func TestLoadAllowRejects(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	for _, row := range []string{
		"nolint | a.go | reason: r | owner: o | findings: 1",
		"clocklint | missing.go | reason: r | owner: o | findings: 1",
		"clocklint | a.go | reason: r | owner: o | findings: 0",
		"clocklint | ../a.go | reason: r | owner: o | findings: 1",
		"clocklint | a.go | reason: r | reason: r | findings: 1",
	} {
		write(t, root, "l.allow", row+"\n")
		if _, err := LoadAllow(root, "l.allow", "clocklint"); err == nil {
			t.Fatalf("row %q accepted", row)
		}
	}
}

func TestLoadAllowCovers(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	write(t, root, "l.allow", "clocklint | a.go | reason: r | owner: o | findings: 2\nauthzlint | a.go | reason: r | owner: o | findings: 1\n")
	a, err := LoadAllow(root, "l.allow", "clocklint")
	if err != nil || a.Rows != 2 || !a.Covers("a.go", 2) || a.Covers("a.go", 3) {
		t.Fatalf("err=%v %+v", err, a)
	}
}

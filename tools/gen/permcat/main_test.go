package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = os.Getenv("UPDATE_GOLDEN") != ""

func gen(t *testing.T, extra ...string) (string, string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "atoms_gen.go")
	var so bytes.Buffer
	err := run(append([]string{"-catalog", "testdata", "-no-verify", "-out", out}, extra...), &so)
	return out, so.String(), err
}

func TestGoldenAndCounts(t *testing.T) {
	out, stdout, err := gen(t)
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "permcat: 6 atoms, 7 entitlement keys\n" {
		t.Fatalf("counts line = %q", stdout)
	}
	got, _ := os.ReadFile(out)
	if update {
		_ = os.WriteFile("testdata/atoms_gen.golden", got, 0o644)
	}
	want, _ := os.ReadFile("testdata/atoms_gen.golden")
	if !bytes.Equal(got, want) {
		t.Fatalf("output differs from golden:\n%s", got)
	}
	if i, j := strings.Index(string(got), `"access.request.create"`), strings.Index(string(got), `"rule.manage.team"`); i > j {
		t.Fatal("events are not sorted by type")
	}
}

func TestDeterministic(t *testing.T) {
	a, _, _ := gen(t)
	b, _, _ := gen(t)
	x, _ := os.ReadFile(a)
	y, _ := os.ReadFile(b)
	if len(x) == 0 || !bytes.Equal(x, y) {
		t.Fatal("two runs differ")
	}
}

func TestCheckMode(t *testing.T) {
	out, _, _ := gen(t)
	if _, _, err := gen(t, "-check"); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing output: %v", err)
	}
	var so bytes.Buffer
	if err := run([]string{"-catalog", "testdata", "-no-verify", "-out", out, "-check"}, &so); err != nil {
		t.Fatalf("fresh output reported drift: %v", err)
	}
	_ = os.WriteFile(out, []byte("package permcat\n"), 0o644)
	if err := run([]string{"-catalog", "testdata", "-no-verify", "-out", out, "-check"}, &so); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale output: %v", err)
	}
}

func TestMissingCatalog(t *testing.T) {
	if err := run([]string{"-catalog", "nope"}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected an error")
	}
}

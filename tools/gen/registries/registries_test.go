package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = os.Getenv("UPDATE_GOLDEN") != ""

func gen(t *testing.T, root string, extra ...string) (string, string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "gen", "registries_gen.go")
	var so bytes.Buffer
	args := append([]string{"-root", root, "-catalog", "testdata/catalog", "-no-verify", "-out", out}, extra...)
	err := run(args, &so)
	return out, so.String(), err
}

func TestGoldenAndCounts(t *testing.T) {
	out, stdout, err := gen(t, "testdata/ok")
	if err != nil {
		t.Fatal(err)
	}
	if want := "registries: 2 modules, 3 permissions, 3 settings, 5 event declarations\n"; stdout != want {
		t.Fatalf("counts line = %q", stdout)
	}
	got, _ := os.ReadFile(out)
	if update {
		_ = os.WriteFile("testdata/registries_gen.golden", got, 0o644)
	}
	want, _ := os.ReadFile("testdata/registries_gen.golden")
	if !bytes.Equal(got, want) {
		t.Fatalf("output differs from golden:\n%s", got)
	}
	s := string(got)
	for _, pair := range [][2]string{{`"billing.manage"`, `"issue.create"`}, {`"csat.enabled"`, `"issues.max_sub_issue_depth"`}} {
		if strings.Index(s, pair[0]) > strings.Index(s, pair[1]) {
			t.Fatalf("%s must sort before %s", pair[0], pair[1])
		}
	}
}

func TestDeterministicAcrossRuns(t *testing.T) {
	a, _, _ := gen(t, "testdata/ok")
	b, _, _ := gen(t, "testdata/ok")
	x, _ := os.ReadFile(a)
	y, _ := os.ReadFile(b)
	if len(x) == 0 || !bytes.Equal(x, y) {
		t.Fatal("two runs differ")
	}
}

func TestCheckMode(t *testing.T) {
	if _, _, err := gen(t, "testdata/ok", "-check"); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing output: %v", err)
	}
	out, _, _ := gen(t, "testdata/ok")
	args := []string{"-root", "testdata/ok", "-catalog", "testdata/catalog", "-no-verify", "-out", out, "-check"}
	if err := run(args, &bytes.Buffer{}); err != nil {
		t.Fatalf("fresh output reported drift: %v", err)
	}
	_ = os.WriteFile(out, []byte("package gen\n"), 0o644)
	if err := run(args, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale output: %v", err)
	}
}

func TestMissingCatalog(t *testing.T) {
	if err := run([]string{"-catalog", "nope", "-root", "testdata/ok"}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected an error")
	}
}

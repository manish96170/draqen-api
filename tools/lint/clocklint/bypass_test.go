package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, files map[string]string, allow string) ([]string, error) {
	t.Helper()
	root := t.TempDir()
	files["tools/lint/lint.allow"] = allow
	files["tools/lint/allow.baseline"] = "lint.allow 5\n"
	for rel, src := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := run(root, "tools/lint/lint.allow")
	var s []string
	for _, f := range out {
		s = append(s, f.String())
	}
	return s, err
}

const f = "internal/billing/service_x.go"

func TestM06DotImport(t *testing.T) {
	got, _ := fixture(t, map[string]string{f: "package billing\nimport . \"time\"\nvar now = Now()\n"}, "")
	if len(got) != 1 {
		t.Fatalf("dot-imported Now not flagged: %q", got)
	}
}

func TestM06ShadowedLocal(t *testing.T) {
	src := "package billing\nimport \"time\"\nvar _ = time.Second\nfunc f(time T) { _ = time.Now() }\n"
	if got, _ := fixture(t, map[string]string{f: src}, ""); len(got) != 0 {
		t.Fatalf("local variable named time flagged: %q", got)
	}
}

func TestM06DotImportRand(t *testing.T) {
	got, _ := fixture(t, map[string]string{f: "package billing\nimport . \"github.com/google/uuid\"\nvar id = New()\n"}, "")
	if len(got) != 1 {
		t.Fatalf("dot-imported uuid.New not flagged: %q", got)
	}
}

func TestM11BlankAllowRow(t *testing.T) {
	src := "package billing\nimport \"time\"\nvar n = time.Now()\n"
	for _, row := range []string{
		"clocklint | " + f + " | reason: | owner: F00",
		"clocklint | " + f + " | reason: ok | bogus",
		"clocklint | " + f + " | reason: ok | owner:",
	} {
		got, err := fixture(t, map[string]string{f: src}, row+"\n")
		if err == nil && len(got) == 0 {
			t.Fatalf("row %q silenced the finding without error", row)
		}
	}
}

func TestM11DuplicateRow(t *testing.T) {
	row := "clocklint | " + f + " | reason: r | owner: o | findings: 1\n"
	if _, err := fixture(t, map[string]string{f: "package billing\n"}, row+row); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate row accepted: %v", err)
	}
}

func TestM11NewFindingNotMasked(t *testing.T) {
	src := "package billing\nimport \"time\"\nvar a = time.Now()\nvar b = time.Now()\n"
	row := "clocklint | " + f + " | reason: r | owner: o | findings: 1\n"
	if got, _ := fixture(t, map[string]string{f: src}, row); len(got) == 0 {
		t.Fatal("second finding masked by a one-finding exception")
	}
}

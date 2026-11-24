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

const tail = " | reason: r | owner: o | findings: 1 | expires: 2999-01-01\n"

func row(site, id string) string {
	return "clocklint | " + f + " | site: " + site + " | id: " + id + tail
}

func TestM11BlankAllowRow(t *testing.T) {
	src := "package billing\nimport \"time\"\nvar n = time.Now()\n"
	for _, r := range []string{
		"clocklint | " + f + " | site: - | id: time.Now | reason: | owner: F00 | findings: 1 | expires: 2999-01-01",
		"clocklint | " + f + " | site: - | id: time.Now | reason: ok | bogus",
		"clocklint | " + f + " | site: - | id: time.Now | reason: ok | owner: | findings: 1 | expires: 2999-01-01",
	} {
		got, err := fixture(t, map[string]string{f: src}, r+"\n")
		if err == nil && len(got) == 0 {
			t.Fatalf("row %q silenced the finding without error", r)
		}
	}
}

func TestM11DuplicateRow(t *testing.T) {
	r := row("-", "time.Now")
	if _, err := fixture(t, map[string]string{f: "package billing\n"}, r+r); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate row accepted: %v", err)
	}
}

func TestM11NewFindingNotMasked(t *testing.T) {
	src := "package billing\nimport \"time\"\nvar a = time.Now()\nvar b = time.Now()\n"
	if got, _ := fixture(t, map[string]string{f: src}, row("-", "time.Now")); len(got) != 1 {
		t.Fatalf("want exactly the second finding, got %q", got)
	}
}

const bad = "package billing\nimport \"time\"\nfunc Other() { _ = time.Now() }\n"

func TestM01ReplacementViolationNotHidden(t *testing.T) {
	got, _ := fixture(t, map[string]string{f: bad}, row("Plan", "github.com/google/uuid.New"))
	if len(got) != 2 {
		t.Fatalf("want the new time.Now finding and the stale row, got %q", got)
	}
}

func TestM01MatchingRowHides(t *testing.T) {
	if got, err := fixture(t, map[string]string{f: bad}, row("Other", "time.Now")); err != nil || len(got) != 0 {
		t.Fatalf("exact row must hide its finding: %q %v", got, err)
	}
}

func TestM01SameFileOtherFunctionNotHidden(t *testing.T) {
	src := bad + "func Third() { _ = time.Now() }\n"
	if got, _ := fixture(t, map[string]string{f: src}, row("Other", "time.Now")); len(got) != 1 {
		t.Fatalf("a finding in another function must stay: %q", got)
	}
}

func TestN02MandatoryFieldsAndExpiry(t *testing.T) {
	for _, r := range []string{
		"clocklint | " + f + " | site: Other | id: time.Now | reason: r | owner: o | findings: 1\n",
		"clocklint | " + f + " | site: Other | id: time.Now | reason: r | owner: o | expires: 2999-01-01\n",
		"clocklint | " + f + " | id: time.Now | reason: r | owner: o | findings: 1 | expires: 2999-01-01\n",
		"clocklint | " + f + " | site: Other | id: time.Now | reason: r | owner: o | findings: 1 | expires: 2020-01-01\n",
	} {
		if _, err := fixture(t, map[string]string{f: bad}, r); err == nil {
			t.Fatalf("row %q accepted", r)
		}
	}
}

func TestN01UnsupportedLintNames(t *testing.T) {
	for _, l := range []string{"flaglint", "visibilitylint", "nolint"} {
		r := strings.Replace(row("Other", "time.Now"), "clocklint", l, 1)
		if _, err := fixture(t, map[string]string{f: bad}, r); err == nil {
			t.Fatalf("lint name %s accepted", l)
		}
	}
}

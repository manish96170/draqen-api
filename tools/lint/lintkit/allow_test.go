package lintkit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

const mid = " | site: F | id: x | reason: r | owner: o | findings: 1 | expires: 2999-01-01"

func TestLoadAllowRejects(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	for _, row := range []string{
		"nolint | a.go" + mid,
		"flaglint | a.go" + mid,
		"visibilitylint | a.go" + mid,
		"clocklint | missing.go" + mid,
		"clocklint | a.go | site: F | id: x | reason: r | owner: o | findings: 0 | expires: 2999-01-01",
		"clocklint | ../a.go" + mid,
		"clocklint | a.go | site: F | id: x | reason: r | reason: r | findings: 1 | expires: 2999-01-01",
		"clocklint | a.go | id: x | reason: r | owner: o | findings: 1 | expires: 2999-01-01",
		"clocklint | a.go | site: F | reason: r | owner: o | findings: 1 | expires: 2999-01-01",
		"clocklint | a.go | site: F | id: x | owner: o | findings: 1 | expires: 2999-01-01",
		"clocklint | a.go | site: F | id: x | reason: r | findings: 1 | expires: 2999-01-01",
		"clocklint | a.go | site: F | id: x | reason: r | owner: o | expires: 2999-01-01",
		"clocklint | a.go | site: F | id: x | reason: r | owner: o | findings: 1",
	} {
		write(t, root, "l.allow", row+"\n")
		if _, err := LoadAllow(root, "l.allow", "clocklint"); err == nil {
			t.Fatalf("row %q accepted", row)
		}
	}
	for _, row := range []string{"a.go | reason: r | owner: o | findings: 1", "a.go | reason: r | owner: o | findings: 1 | expires: nope"} {
		write(t, root, "s.allow", row+"\n")
		if _, err := LoadAllow(root, "s.allow", ""); err == nil {
			t.Fatalf("smallfiles row %q accepted", row)
		}
	}
}

func TestMatchIsPerSiteAndID(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	write(t, root, "l.allow", "clocklint | a.go"+mid+"\n")
	a, err := LoadAllow(root, "l.allow", "clocklint")
	if err != nil || a.Match("a.go", "G", "x") || a.Match("a.go", "F", "y") || a.Match("b.go", "F", "x") {
		t.Fatalf("err=%v: a row must cover only its own site and id", err)
	}
	if len(a.StaleRows()) != 1 || !a.Match("a.go", "F", "x") || a.Match("a.go", "F", "x") || len(a.StaleRows()) != 0 {
		t.Fatal("one finding per count, and a seen row is not stale")
	}
}

func TestLegacyCovers(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	write(t, root, "s.allow", "a.go | reason: r | owner: o | findings: 2 | expires: 2999-01-01\n")
	a, err := LoadAllow(root, "s.allow", "")
	if err != nil || !a.Covers("a.go", 2) || a.Covers("a.go", 3) || len(a.Stale()) != 0 {
		t.Fatalf("err=%v %+v", err, a)
	}
}

func TestExpiryIsUTCDate(t *testing.T) {
	last := time.Date(2030, 1, 1, 23, 59, 59, 0, time.UTC)
	tz := time.FixedZone("x", 9*3600)
	for _, c := range []struct {
		now  time.Time
		want bool
	}{{last, false}, {last.Add(time.Second), true}, {last.In(tz), false}, {last.Add(time.Second).In(tz), true}} {
		if got, _ := Expired("2030-01-01", c.now); got != c.want {
			t.Errorf("%v: expired=%v want %v", c.now, got, c.want)
		}
	}
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	write(t, root, "l.allow", "clocklint | a.go | site: F | id: x | reason: r | owner: o | findings: 1 | expires: 2030-01-01\n")
	if _, err := LoadAllowAt(root, "l.allow", "clocklint", last); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAllowAt(root, "l.allow", "clocklint", last.Add(time.Second)); err == nil {
		t.Fatal("expired row accepted")
	}
}

func TestAllowPartsReadLaneFiles(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	write(t, root, "b.go", "package b\n")
	row := func(p string) string { return "clocklint | " + p + mid + "\n" }
	write(t, root, "x/lint.allow", row("a.go"))
	write(t, root, "x/lint.allow.d/B.txt", "# lane B\n"+row("b.go"))
	write(t, root, "x/lint.allow.d/notes.md", "ignored")
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	a, err := LoadAllowAt(root, "x/lint.allow", "clocklint", now)
	if err != nil || a.Rows != 2 || !a.Match("a.go", "F", "x") || !a.Match("b.go", "F", "x") {
		t.Fatalf("base and lane rows must both load: rows=%d err=%v", a.Rows, err)
	}
	write(t, root, "x/lint.allow.d/C.txt", row("a.go"))
	if _, err := LoadAllowAt(root, "x/lint.allow", "clocklint", now); err == nil {
		t.Fatal("a row repeated across the base file and a lane file must fail as a duplicate")
	}
	parts := AllowParts(root, "x/lint.allow")
	if len(parts) != 3 || parts[0] != "x/lint.allow" || parts[1] != "x/lint.allow.d/B.txt" {
		t.Fatalf("unexpected parts %v", parts)
	}
	write(t, root, "x/lint.allow.d/C.txt", "clocklint | a.go | bad row\n")
	if _, err := LoadAllowAt(root, "x/lint.allow", "clocklint", now); err == nil || !strings.Contains(err.Error(), "C.txt:1") {
		t.Fatalf("an error must name the lane file, got %v", err)
	}
}

package main

import (
	"reflect"
	"strings"
	"testing"
)

func lines(t *testing.T, root, allow string) []string {
	t.Helper()
	al, err := loadAllow(root, allow)
	if err != nil {
		t.Fatal(err)
	}
	files, err := collect(root)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, f := range files {
		for _, v := range checkFile(root, f, al) {
			s = append(s, v.String())
		}
	}
	return s
}

func TestPositive(t *testing.T) {
	got := lines(t, "testdata/pos", "")
	const nm = "module files are handler_*, service_*, repo_*, module, ports, types, errors, doc or *_test"
	want := []string{
		"internal/issues/handler_big.go:1: file-length: handler file has 85 code lines, limit 80",
		"internal/issues/handler_big.go:9: func-length: Get has 78 lines, warn above 60",
		"internal/issues/handler_big.go:88: one-handler: Put is a second exported handler in this file",
		"internal/issues/helpers.go:1: file-name: " + nm,
		"internal/issues/helpers.go:1: dumping-ground: util/helpers files hold at most 3 funcs",
		"internal/issues/random.go:1: file-name: " + nm,
		"internal/issues/service_huge.go:1: file-length: file has 152 code lines, limit 150",
		"internal/issues/service_huge_test.go:1: file-length: test file has 152 code lines, limit 150",
		"internal/issues/service_long.go:3: func-length: Long has 104 lines, limit 100",
		"internal/issues/service_medium.go:3: func-length: Medium has 64 lines, warn above 60",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

func TestNegative(t *testing.T) {
	if got := lines(t, "testdata/neg", ""); len(got) != 0 {
		t.Fatalf("unexpected findings: %q", got)
	}
}

func TestAllowList(t *testing.T) {
	if got := lines(t, "testdata/allow", ""); len(got) != 1 {
		t.Fatalf("without allow-list want 1 finding, got %q", got)
	}
	if got := lines(t, "testdata/allow", "smallfiles.allow"); len(got) != 0 {
		t.Fatalf("allow-listed file reported: %q", got)
	}
	if _, err := loadAllow("testdata/badallow", "smallfiles.allow"); err == nil || !strings.Contains(err.Error(), "reason") {
		t.Fatalf("row without reason must be rejected, got %v", err)
	}
}

func TestCountCode(t *testing.T) {
	src := "package a\n\n// c\n/* b\nstill */ var x = 1\n/* one */\nvar y = 2 // t\n"
	if n := countCode(src); n != 3 {
		t.Fatalf("got %d, want 3", n)
	}
}

func TestRepoClean(t *testing.T) {
	if got := lines(t, "../../..", "tools/lint/smallfiles.allow"); len(got) != 0 {
		t.Fatalf("repo violations: %q", got)
	}
}

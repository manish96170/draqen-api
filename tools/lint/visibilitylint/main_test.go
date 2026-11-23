package main

import (
	"reflect"
	"strings"
	"testing"
)

const reg = "internal/platform/visibility/entities.yaml"

func TestPositive(t *testing.T) {
	out, err := run("testdata/pos", reg, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"internal/issues/repo_bad.go:11: visibility: Count reads comment table comments without Composer.Compose",
		"internal/issues/repo_bad.go:3: visibility: List reads issue table issues without Composer.Compose",
		"internal/issues/repo_bad.go:7: visibility: Links reads issue table issue_links without Composer.Compose",
	}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("got\n%q\nwant\n%q", out, want)
	}
}

func TestNegative(t *testing.T) {
	if out, err := run("testdata/neg", reg, false); err != nil || len(out) != 0 {
		t.Fatalf("err=%v findings=%q", err, out)
	}
}

func TestMissingRegistry(t *testing.T) {
	if out, err := run("testdata/none", reg, false); err != nil || len(out) != 0 {
		t.Fatalf("absent registry must register nothing: err=%v findings=%q", err, out)
	}
	if _, err := run("testdata/none", reg, true); err == nil {
		t.Fatal("-require-registry must fail on a missing registry")
	}
}

func TestBadRegistry(t *testing.T) {
	for dir, frag := range map[string]string{"bad": "field provider not found", "dup": "already registered"} {
		_, err := run("testdata/"+dir, reg, false)
		if err == nil || !strings.Contains(err.Error(), frag) {
			t.Fatalf("%s: err=%v, want %q", dir, err, frag)
		}
	}
}

func TestRepoClean(t *testing.T) {
	if out, err := run("../../..", reg, false); err != nil || len(out) != 0 {
		t.Fatalf("err=%v findings=%q", err, out)
	}
}

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func frag(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T, dupe bool) string {
	dir := t.TempDir()
	frag(t, dir, "_base.yaml", "openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\npaths: {}\n")
	frag(t, dir, "a.yaml", "paths:\n  /x:\n    get: {operationId: getA, tags: [t]}\n")
	if dupe {
		frag(t, dir, "b.yaml", "paths:\n  /x:\n    get: {operationId: getB, tags: [t]}\n")
	}
	return dir
}

func TestRunWritesFilesAndCheckWritesNothing(t *testing.T) {
	dir, out := fixture(t, false), filepath.Join(t.TempDir(), "out")
	var so, se bytes.Buffer
	if c := run([]string{"-dir", dir, "-out", out, "-check"}, &so, &se); c != 0 || !strings.Contains(so.String(), "deterministic") {
		t.Fatalf("check: %d %s", c, se.String())
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("-check wrote files")
	}
	if c := run([]string{"-dir", dir, "-out", out}, &so, &se); c != 0 {
		t.Fatalf("write: %d %s", c, se.String())
	}
	for _, n := range []string{"openapi.yaml", "openapi.json", "openapi.public.yaml", "operations.json"} {
		if _, err := os.Stat(filepath.Join(out, n)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRunReportsProblemsAndUsage(t *testing.T) {
	var so, se bytes.Buffer
	if c := run([]string{"-dir", fixture(t, true), "-check"}, &so, &se); c != 1 || !strings.Contains(se.String(), "E_PATH_CONFLICT /x get in a.yaml, b.yaml") {
		t.Fatalf("conflict: %d %s", c, se.String())
	}
	if c := run([]string{"-nope"}, &so, &se); c != 2 {
		t.Fatalf("usage: %d", c)
	}
}

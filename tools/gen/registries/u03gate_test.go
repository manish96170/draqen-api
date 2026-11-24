package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// U03 gate: the catalogue this generator reads must also pass the eventcat and permcat commands. Since U76 all three decode with
// tools/gen/internal/vocab, so the first test is a smoke check and the second the divergence test.
func runU03(t *testing.T, tool, catalog string) (string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out.go")
	cmd := exec.Command("go", "run", "../"+tool, "-catalog", catalog, "-out", out, "-no-verify")
	b, err := cmd.CombinedOutput()
	return string(b), err
}

func TestCatalogPassesU03Validation(t *testing.T) {
	dir := os.Getenv("DRAQEN_CATALOGS")
	if dir == "" {
		t.Skip("DRAQEN_CATALOGS not set (the fixture is not a full U03 catalogue)")
	}
	for _, tool := range []string{"eventcat", "permcat"} {
		if out, err := runU03(t, tool, dir); err != nil {
			t.Fatalf("%s rejects the catalogue: %v\n%s", tool, err, out)
		}
	}
}

// U76 divergence test: an unknown top-level section in either catalogue fails the same way in all three generators.
func TestUnknownSectionFailsSameWayInAllThree(t *testing.T) {
	for _, f := range []string{"events.merged.yaml", "permissions.merged.yaml"} {
		dir := t.TempDir()
		for _, g := range []string{"events.merged.yaml", "permissions.merged.yaml"} {
			b, err := os.ReadFile(filepath.Join("testdata/catalog", g))
			if err != nil {
				t.Fatal(err)
			}
			if g == f {
				b = append(b, "\nnot_a_catalogue_section: surprise\n"...)
			}
			if err := os.WriteFile(filepath.Join(dir, g), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		_, err := loadVocab(dir, false)
		if err == nil || !strings.Contains(err.Error(), f+":") || !strings.Contains(err.Error(), "unknown top-level section") {
			t.Fatalf("registries accepts an unknown section in %s: %v", f, err)
		}
		tool := map[string]string{"events.merged.yaml": "eventcat", "permissions.merged.yaml": "permcat"}[f]
		out, runErr := runU03(t, tool, dir)
		if runErr == nil || !strings.Contains(out, "unknown top-level section: not_a_catalogue_section: surprise") {
			t.Fatalf("%s must reject the unknown section: %v\n%s", tool, runErr, out)
		}
	}
}

// Decoding is shared but validation is not: permcat enforces the U82 rules that registries does not, so the U03 gate must run first.
func TestPermcatGateRejectsWhatRegistriesDecodes(t *testing.T) {
	dir := t.TempDir()
	for _, g := range []string{"events.merged.yaml", "permissions.merged.yaml"} {
		b, err := os.ReadFile(filepath.Join("testdata/catalog", g))
		if err != nil {
			t.Fatal(err)
		}
		if g == "permissions.merged.yaml" {
			b = []byte(strings.Replace(string(b), `member_types: ["internal"]`, `member_types: []`, 1))
		}
		if err := os.WriteFile(filepath.Join(dir, g), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := loadVocab(dir, false); err != nil {
		t.Fatalf("registries decoding should accept the catalogue: %v", err)
	}
	out, err := runU03(t, "permcat", dir)
	if err == nil || !strings.Contains(out, "permissions.merged.yaml:6: atom issue.create has no member_types") {
		t.Fatalf("permcat must reject the catalogue: %v\n%s", err, out)
	}
}

// A duplicate inline top-level key is rejected by all three generators with file:line.
func TestDuplicateInlineKeyRejected(t *testing.T) {
	dir := t.TempDir()
	for _, g := range []string{"events.merged.yaml", "permissions.merged.yaml"} {
		b, err := os.ReadFile(filepath.Join("testdata/catalog", g))
		if err != nil {
			t.Fatal(err)
		}
		if g == "events.merged.yaml" {
			b = append(b, "\ncatalog_version: 999\n"...)
		}
		if err := os.WriteFile(filepath.Join(dir, g), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := loadVocab(dir, false); err == nil || !strings.Contains(err.Error(), "events.merged.yaml:") || !strings.Contains(err.Error(), "duplicate catalog_version") {
		t.Fatalf("registries accepts a duplicate key: %v", err)
	}
	out, err := runU03(t, "eventcat", dir)
	if err == nil || !strings.Contains(out, "duplicate catalog_version") {
		t.Fatalf("eventcat must reject: %v\n%s", err, out)
	}
}

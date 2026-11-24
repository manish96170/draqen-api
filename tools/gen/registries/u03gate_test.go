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

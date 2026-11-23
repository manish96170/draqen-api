package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// U03 gate (M05, proposal awaiting owner confirmation): the eventcat and permcat commands are package main and cannot be imported, so
// the catalogue this generator reads must also pass their own validation. CI runs the same two commands; this test proves they accept
// the catalogue and that they reject what vocab.go alone would let through.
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

func TestU03RejectsWhatVocabAlonePermits(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"events.merged.yaml", "permissions.merged.yaml"} {
		b, err := os.ReadFile(filepath.Join("testdata/catalog", f))
		if err != nil {
			t.Fatal(err)
		}
		if f == "events.merged.yaml" {
			b = append(b, "\nnot_a_catalogue_section: surprise\n"...)
		}
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := loadVocab(dir, false); err != nil {
		t.Skipf("vocab already rejects it (gap closed): %v", err)
	}
	out, err := runU03(t, "eventcat", dir)
	if err == nil || !strings.Contains(out, "unknown top-level section") {
		t.Fatalf("eventcat must reject the unknown section: %v\n%s", err, out)
	}
}

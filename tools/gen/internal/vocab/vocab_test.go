package vocab

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanRejectsUnknownSectionForBothCatalogues(t *testing.T) {
	for name, sp := range map[string]Spec{"events": eventSpec, "permissions": permSpec} {
		for _, src := range []string{"surprise:\n", "surprise: 1\n", "surprise\n"} {
			_, err := Scan("f", []byte("catalog_version: 2\n"+src), sp)
			if err == nil || !strings.Contains(err.Error(), "f:2: unknown top-level section") {
				t.Errorf("%s accepted %q: %v", name, src, err)
			}
		}
	}
}

func TestScanRejectsDuplicateSectionAndColumn(t *testing.T) {
	if _, err := Scan("f", []byte("events:\nevents:\n"), eventSpec); err == nil || !strings.Contains(err.Error(), "duplicate events: section") {
		t.Errorf("duplicate section: %v", err)
	}
	src := "events:\n  - type: \"a\"\n    store: \"x\"\n    store: \"y\"\n"
	if _, err := Scan("f", []byte(src), eventSpec); err == nil || !strings.Contains(err.Error(), "duplicate column store") {
		t.Errorf("duplicate column: %v", err)
	}
}

func TestLoadReadsBothCataloguesAndFailsWhenMissing(t *testing.T) {
	if _, err := Load(t.TempDir(), false); err == nil {
		t.Fatal("missing catalogue accepted")
	}
	dir := t.TempDir()
	for _, f := range []string{"events.merged.yaml", "permissions.merged.yaml"} {
		b, err := os.ReadFile(filepath.Join("../../registries/testdata/catalog", f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	v, err := Load(dir, false)
	if err != nil || len(v.Atoms) != 3 || len(v.Events) != 3 || len(v.Entitlements) != 2 {
		t.Fatalf("got %+v, %v", v, err)
	}
}

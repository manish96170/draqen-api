package main

import (
	"os"
	"testing"
)

// TestRealCatalogue runs only when DRAQEN_CATALOGS points at the docs catalogs directory.
func TestRealCatalogue(t *testing.T) {
	dir := os.Getenv("DRAQEN_CATALOGS")
	if dir == "" {
		t.Skip("DRAQEN_CATALOGS not set")
	}
	v, err := loadVocab(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Atoms) != 438 || len(v.Entitlements) != 95 || len(v.Events) != 825 {
		t.Fatalf("atoms=%d entitlements=%d events=%d", len(v.Atoms), len(v.Entitlements), len(v.Events))
	}
}

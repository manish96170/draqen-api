package main

import (
	"os"
	"testing"

	"github.com/manish96170/draqen-api/tools/gen/internal/vocab"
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
	pf, psrc, err := vocab.ReadMerged(dir, "permissions.merged.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	pc, err := vocab.ParsePermissions(pf, psrc)
	if err != nil {
		t.Fatal(err)
	}
	ef, esrc, err := vocab.ReadMerged(dir, "events.merged.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	events, err := vocab.ParseEvents(ef, esrc)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Atoms) != len(pc.Atoms) || len(v.Entitlements) != len(pc.Entitlements) || len(v.Events) != len(events) || len(v.Atoms) == 0 || len(v.Events) == 0 {
		t.Fatalf("atoms=%d entitlements=%d events=%d, snapshot has %d/%d/%d", len(v.Atoms), len(v.Entitlements), len(v.Events), len(pc.Atoms), len(pc.Entitlements), len(events))
	}
}

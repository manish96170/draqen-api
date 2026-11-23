package migrate

import (
	"strings"
	"testing"
)

const hdr = "-- +module: m\n-- +phase: expand\n-- +goose Up\n"

func TestParseFileOK(t *testing.T) {
	src := "-- +module: m\n-- +phase: expand\n-- +depends: a@20260101000000, b@20260101000001\n-- +notx\n-- +release: 1.4.0\n-- +goose Up\nCREATE INDEX CONCURRENTLY i ON t (a);\n-- +goose Down\nDROP INDEX i;\n"
	f, err := ParseFile("m", "20260301000000_add_idx.sql", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if !f.NoTx || len(f.Depends) != 2 || len(f.Up) != 1 || len(f.Down) != 1 || f.Release != "1.4.0" || f.Checksum != Checksum([]byte(src)) || f.Name != "add_idx" {
		t.Fatalf("%+v", f)
	}
}

func TestParseFileRejects(t *testing.T) {
	cases := map[string][2]string{
		"bad name":         {"20260301000000.sql", hdr + "SELECT 1;"},
		"bad timestamp":    {"20261301000000_x.sql", hdr + "SELECT 1;"},
		"short version":    {"0006_x.sql", hdr + "SELECT 1;"},
		"module mismatch":  {"20260301000000_x.sql", "-- +module: other\n-- +phase: expand\n-- +goose Up\nSELECT 1;"},
		"phase mismatch":   {"20260301000000_x.sql", "-- +module: m\n-- +phase: contract\n-- +goose Up\nSELECT 1;"},
		"missing module":   {"20260301000000_x.sql", "-- +phase: expand\n-- +goose Up\nSELECT 1;"},
		"missing up":       {"20260301000000_x.sql", "-- +module: m\n-- +phase: expand\nSELECT 1;"},
		"stmt before up":   {"20260301000000_x.sql", "-- +module: m\n-- +phase: expand\nSELECT 1;\n-- +goose Up\nSELECT 2;"},
		"unknown marker":   {"20260301000000_x.sql", "-- +module: m\n-- +phase: expand\n-- +bogus\n-- +goose Up\nSELECT 1;"},
		"repeated":         {"20260301000000_x.sql", "-- +module: m\n-- +module: m\n-- +phase: expand\n-- +goose Up\nSELECT 1;"},
		"late header":      {"20260301000000_x.sql", hdr + "SELECT 1;\n-- +notx\n"},
		"notx value":       {"20260301000000_x.sql", "-- +module: m\n-- +phase: expand\n-- +notx: no\n-- +goose Up\nSELECT 1;"},
		"bad depends":      {"20260301000000_x.sql", "-- +module: m\n-- +phase: expand\n-- +depends: nope\n-- +goose Up\nSELECT 1;"},
		"bad release":      {"20260301000000_x.sql", "-- +module: m\n-- +phase: expand\n-- +release: v1\n-- +goose Up\nSELECT 1;"},
		"empty up":         {"20260301000000_x.sql", hdr},
		"contract no dep":  {"20260301000000_x.contract.sql", "-- +module: m\n-- +phase: contract\n-- +goose Up\nDROP TABLE t;"},
		"contract down":    {"20260301000000_x.contract.sql", "-- +module: m\n-- +phase: contract\n-- +depends: m@20260101000000\n-- +goose Up\nDROP TABLE t;\n-- +goose Down\nSELECT 1;"},
		"untokenizable":    {"20260301000000_x.sql", hdr + "SELECT 'x;"},
		"unknown goose":    {"20260301000000_x.sql", "-- +module: m\n-- +phase: expand\n-- +goose Sideways\n-- +goose Up\nSELECT 1;"},
		"marker same line": {"20260301000000_x.sql", hdr + "SELECT 1; -- +notx"},
	}
	for name, c := range cases {
		if _, err := ParseFile("m", c[0], []byte(c[1])); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestParseContractFile(t *testing.T) {
	src := "-- +module: m\n-- +phase: contract\n-- +depends: m@20260101000000\n-- +goose Up\nDROP TABLE t;\n"
	f, err := ParseFile("m", "20260301000000_drop.contract.sql", []byte(src))
	if err != nil || f.Phase != Contract {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := ParseFile("m", "20260301000000_drop.sql", []byte(src)); err == nil || !strings.Contains(err.Error(), "phase") {
		t.Fatalf("a contract header in an expand file name must fail: %v", err)
	}
}

func TestLongRunningMarker(t *testing.T) {
	hdr := "-- +module: m\n-- +phase: expand\n-- +notx\n-- +long-running: backfill index\n-- +goose Up\nSELECT 1;\n"
	if _, err := ParseFile("m", "20260101000000_a.sql", []byte(hdr)); err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(hdr, "backfill index", "", 1)
	if _, err := ParseFile("m", "20260101000000_a.sql", []byte(bad)); err == nil {
		t.Fatal("a reason is required")
	}
}

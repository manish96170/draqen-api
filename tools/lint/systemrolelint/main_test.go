package main

import (
	"reflect"
	"testing"
)

func lines(t *testing.T, root string) []string {
	t.Helper()
	out, err := run(root, "tools/lint/lint.allow")
	if err != nil {
		t.Fatal(err)
	}
	s := []string{}
	for _, f := range out {
		s = append(s, f.String())
	}
	return s
}

func TestPositive(t *testing.T) {
	const f = "internal/worker/claim.go"
	want := []string{
		f + ":19: system-tenant-table: system-role code names tenant table members: read and write it as draqen_app after the claim (db.Claim)",
		f + ":25: system-tenant-table: system-role code names tenant table issues: read and write it as draqen_app after the claim (db.Claim)",
		f + ":35: system-tenant-table: system-role code names tenant table issues: read and write it as draqen_app after the claim (db.Claim)",
		f + ":41: role-switch: role switching belongs to internal/platform/db; use db.Claim (two pools)",
	}
	if got := lines(t, "testdata/pos"); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

func TestNegative(t *testing.T) {
	if got := lines(t, "testdata/neg"); len(got) != 0 {
		t.Fatalf("unexpected findings: %q", got)
	}
}

func TestRepoClean(t *testing.T) {
	if got := lines(t, "../../.."); len(got) != 0 {
		t.Fatalf("repo violations: %q", got)
	}
}

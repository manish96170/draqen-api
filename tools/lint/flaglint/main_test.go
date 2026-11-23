package main

import (
	"reflect"
	"testing"
	"time"
)

var today = time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)

func lines(t *testing.T, root string) []string {
	t.Helper()
	out, err := run(root, today)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, f := range out {
		s = append(s, f.String())
	}
	return s
}

func TestPositive(t *testing.T) {
	const sql, gof = "db/migrations/config/0002_flags.sql", "internal/issues/service_x.go"
	want := []string{
		sql + ":2: flag-default-on: flag f21.sync_two_way is seeded enabled; new flags default off",
		sql + ":2: flag-expired: flag old.beta expired on 2026-03-01; remove it in code and seed",
		sql + ":7: flag-default-on: flag mcp.enabled is seeded enabled; new flags default off",
		sql + ":8: flag-seed: column and value counts differ",
		gof + ":5: flag-undefined: flag never.defined has no feature_flags seed row",
		gof + ":6: flag-key-nonconst: Enabled key must be a constant",
		gof + ":7: flag-undefined: flag also.missing has no feature_flags seed row",
		gof + ":8: flag-key-nonconst: Variant key must be a constant",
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

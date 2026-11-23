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
	var s []string
	for _, f := range out {
		s = append(s, f.String())
	}
	return s
}

func TestPositive(t *testing.T) {
	const f = "internal/issues/repo_bad.go"
	want := []string{
		f + ":10: guc: tenant GUC handling belongs to internal/platform/db",
		f + ":11: platform-table: platform table outbox is touched only through internal/platform packages",
		f + ":12: platform-table: platform table consumer_inbox is touched only through internal/platform packages",
		f + ":6: sql-sink: QueryRow receives inline SQL; use sqlc output or sqlb",
		f + ":7: sql-sink: Exec receives inline SQL; use sqlc output or sqlb",
		f + ":8: sql-sink: Query receives inline SQL; use sqlc output or sqlb",
		f + ":9: guc: tenant GUC handling belongs to internal/platform/db",
		f + ":9: sql-sink: Exec receives inline SQL; use sqlc output or sqlb",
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

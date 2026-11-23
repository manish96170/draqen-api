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
	const f = "internal/issues/service_bad.go"
	want := []string{
		f + ":10: atom-const: Plan atom must be a constant, not a computed value",
		f + ":11: decision-forge: authz.Decision{Allow: true} built outside the authz engine",
		f + ":6: result-dropped: Require error is dropped",
		f + ":7: result-dropped: Can Decision is discarded",
		f + ":8: atom-const: Require atom must be a constant, not a computed value",
		f + ":8: result-dropped: Require error is dropped",
		f + ":9: atom-const: Can atom must be a constant, not a computed value",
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

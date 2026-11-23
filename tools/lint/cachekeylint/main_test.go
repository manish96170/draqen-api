package main

import (
	"reflect"
	"testing"
)

func lines(t *testing.T, root string) []string {
	t.Helper()
	out, err := run(root)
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
	want := []string{
		"internal/svc/bad.go:14: cachekey: key-not-tenantcache: constant key",
		"internal/svc/bad.go:15: cachekey: key-not-tenantcache: key built by concatenation",
		"internal/svc/bad.go:16: cachekey: key-not-tenantcache: key built by a call that is not tenantcache.Key or MustKey (fmt.Sprintf, helper)",
		"internal/svc/bad.go:18: cachekey: error-key: error key: nil workspace",
		"internal/svc/bad.go:21: cachekey: error-key: cache access in the branch where the key is an error key",
	}
	if got := lines(t, "testdata/pos"); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestNegative(t *testing.T) {
	if got := lines(t, "testdata/neg"); len(got) != 0 {
		t.Fatalf("unexpected findings: %q", got)
	}
}

func TestRepoClean(t *testing.T) {
	if testing.Short() {
		t.Skip("type-checks the whole repository")
	}
	if got := lines(t, "../../.."); len(got) != 0 {
		t.Fatalf("repo violations: %q", got)
	}
}

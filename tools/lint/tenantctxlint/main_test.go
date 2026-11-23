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
		"internal/svc/bad.go:7: tenantctx: pkg-var-tenant: package-level variable currentWorkspace: its type or name can hold request or tenant data; keep tenant data in RequestContext or a tenantcache",
		"internal/svc/bad.go:9: tenantctx: tenant-write: write to package-level currentWorkspace in Remember touches request or tenant data; keep it in RequestContext or a tenantcache",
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

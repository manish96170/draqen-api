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
	got := lines(t, "testdata/pos")
	want := []string{
		"internal/svc/bad.go:11: tenantctx: tenant-write: write to package-level sessions in init() touches request or tenant data; keep it in RequestContext or a tenantcache",
		"internal/svc/bad.go:13: tenantctx: tier-branch: branching on a tier outside internal/platform/db; tiers differ only in DSN, search_path and role",
		"internal/svc/bad.go:5: tenantctx: pkg-var-tenant: package-level variable currentWorkspace: its name is tenant-capable; keep tenant data in RequestContext or a tenantcache",
		"internal/svc/bad.go:7: tenantctx: pkg-var-tenant: package-level variable sessions: its name is tenant-capable; keep tenant data in RequestContext or a tenantcache",
		"internal/svc/bad.go:9: tenantctx: tenant-write: write to package-level sessions in Remember touches request or tenant data; keep it in RequestContext or a tenantcache",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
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

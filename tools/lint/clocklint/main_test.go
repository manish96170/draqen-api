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
	got := lines(t, "testdata/pos")
	want := []string{
		"cmd/server/main.go:5: clock: time.Until outside clock/ids; use platform/clock or platform/ids",
		"internal/billing/service_bad.go:12: clock: time.Now outside clock/ids; use platform/clock or platform/ids",
		"internal/billing/service_bad.go:13: clock: time.Since outside clock/ids; use platform/clock or platform/ids",
		"internal/billing/service_bad.go:14: clock: math/rand.Intn outside clock/ids; use platform/clock or platform/ids",
		"internal/billing/service_bad.go:15: clock: math/rand/v2.IntN outside clock/ids; use platform/clock or platform/ids",
		"internal/billing/service_bad.go:16: clock: github.com/google/uuid.New outside clock/ids; use platform/clock or platform/ids",
		"internal/billing/service_bad.go:17: clock: github.com/google/uuid.NewString outside clock/ids; use platform/clock or platform/ids",
		"internal/billing/service_bad.go:18: clock: time.Now outside clock/ids; use platform/clock or platform/ids",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

func TestNegative(t *testing.T) {
	if got := lines(t, "testdata/neg"); len(got) != 0 {
		t.Fatalf("unexpected findings: %q", got)
	}
}

func TestAllowList(t *testing.T) {
	if got := lines(t, "testdata/allow"); len(got) != 0 {
		t.Fatalf("allow-listed file reported: %q", got)
	}
}

func TestRepoClean(t *testing.T) {
	if got := lines(t, "../../.."); len(got) != 0 {
		t.Fatalf("repo violations: %q", got)
	}
}

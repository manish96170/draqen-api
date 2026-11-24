//go:build dbtest

package db

import (
	"fmt"
	"os"
	"testing"
)

// unavailable ends a test that cannot get its container. With DRAQEN_TEST_REQUIRE_DOCKER=1 (CI) it FAILS; without it the test is
// skipped and a loud line goes to stderr, so a skipped container suite is never read as a pass.
func unavailable(t *testing.T, format string, args ...any) {
	t.Helper()
	msg := fmt.Sprintf(format, args...)
	if os.Getenv("DRAQEN_TEST_REQUIRE_DOCKER") == "1" {
		t.Fatalf("container suite cannot run and DRAQEN_TEST_REQUIRE_DOCKER=1: %s", msg)
	}
	fmt.Fprintf(os.Stderr, "!!! SKIPPED, NOT PASSED: %s: %s (set DRAQEN_TEST_REQUIRE_DOCKER=1 to make this a failure)\n", t.Name(), msg)
	t.Skipf("SKIPPED, NOT PASSED: %s", msg)
}

// Package dockerreq lets the dbtest helpers fail instead of skip when DRAQEN_TEST_REQUIRE_DOCKER=1 (CI), so a missing or broken
// Docker can never turn a database suite into a silent pass.
package dockerreq

import (
	"os"
	"testing"
)

// Unavailable skips the test, or fails it when DRAQEN_TEST_REQUIRE_DOCKER=1.
func Unavailable(t testing.TB, format string, args ...any) {
	t.Helper()
	if os.Getenv("DRAQEN_TEST_REQUIRE_DOCKER") == "1" {
		t.Fatalf("docker required (DRAQEN_TEST_REQUIRE_DOCKER=1): "+format, args...)
	}
	t.Skipf(format, args...)
}

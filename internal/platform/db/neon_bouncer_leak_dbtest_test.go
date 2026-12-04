//go:build dbtest

package db_test

import (
	"os"
	"strings"
	"syscall"
	"testing"
)

// Every case injects a failure after creation (or during it), then asserts the failure was reached, the resources were created with the
// run prefix, token and testkit labels, and that nothing remains.
func TestBouncerCleansEveryExitPath(t *testing.T) {
	for _, tc := range []struct {
		name, fault, want string
		sig               os.Signal
		ok                func(child) bool
	}{
		{"fatal", "fatal", "injected failure", nil, func(c child) bool { return c.exited(1) }},
		{"panic", "panic", "injected panic", nil, func(c child) bool { return c.exited(2) }},
		{"return", "skip", "", nil, func(c child) bool { return c.exited(0) }},
		{"sigint", "wait", "", os.Interrupt, func(c child) bool { return c.signaled(syscall.SIGINT) }},
		{"sigterm", "wait", "", syscall.SIGTERM, func(c child) bool { return c.signaled(syscall.SIGTERM) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := "dq-u102-" + mustHex(4)
			c := runChild(t, []string{"DQ_U102_FAULT=" + tc.fault, "DRAQEN_TEST_CONTAINER_PREFIX=" + prefix}, "ctr.*", tc.sig)
			if !tc.ok(c) || !strings.Contains(c.out, tc.want) {
				t.Fatalf("child outcome %v, output:\n%s", c.err, c.out)
			}
			for _, w := range []string{"network create --label draqen-testkit=1 ", " " + prefix + "-net-", "run -d --rm --name " + prefix + "-", "--label draqen-bouncer-run="} {
				if !strings.Contains(c.logs, w) {
					t.Fatalf("missing %q in docker log:\n%s", w, c.logs)
				}
			}
			if l := c.left(t); len(l) != 0 {
				t.Fatalf("resources remain: %v\n%s", l, c.logs)
			}
		})
	}
}

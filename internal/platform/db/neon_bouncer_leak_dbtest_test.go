//go:build dbtest

package db_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func seed(t *testing.T, dir, file, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fakeDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	seed(t, dir, "docker", fakeDocker)
	if err := os.Chmod(filepath.Join(dir, "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Every case injects a failure after creation. The hook proves from the daemon that both objects exist and are connected before it fails,
// so a helper that creates nothing cannot pass. Then the exit status, creation with prefix, token and labels, and an empty state are asserted.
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
			c := runChild(t, []string{"DQ_U102_FAULT=" + tc.fault, "DRAQEN_TEST_CONTAINER_PREFIX=" + prefix}, "hook", tc.sig)
			if !tc.ok(c) || !strings.Contains(c.out, tc.want) || strings.Contains(c.out, "NOT CREATED") {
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

// An existing same-named object, one that replaces ours between inspect and remove, and an endpoint of someone else are never touched.
func TestBouncerNeverTouchesForeignObjects(t *testing.T) {
	prefix, suffix := "dq-u102-"+mustHex(4), mustHex(3)
	env := []string{"DQ_U102_FAULT=skip", "DQ_U102_SUFFIX=" + suffix, "DRAQEN_TEST_CONTAINER_PREFIX=" + prefix}
	ctr, nw := prefix+"-"+suffix, prefix+"-net-"+suffix
	for _, kind := range []string{"ctr", "net"} {
		t.Run("collision-"+kind, func(t *testing.T) {
			dir := fakeDir(t)
			name := map[string]string{"ctr": ctr, "net": nw}[kind]
			seed(t, dir, kind+"."+name, "ID=foreign --label draqen-bouncer-run=someone-else")
			c := runChildIn(t, dir, "TestBouncerChild", env, "", nil)
			if l := c.left(t); len(l) != 1 || l[0] != kind+"."+name {
				t.Fatalf("foreign %s removed or something remains: %v\n%s", kind, l, c.logs)
			}
		})
	}
	for _, swap := range []struct{ env, file string }{{"SWAP=1", "ctr." + ctr}, {"SWAPNET=1", "net." + nw}} {
		t.Run("replaced-between-inspect-and-remove-"+swap.env, func(t *testing.T) {
			c := runChild(t, append(env, swap.env), "", nil)
			b, _ := os.ReadFile(filepath.Join(c.dir, swap.file))
			if !strings.Contains(string(b), "ID=foreign") {
				t.Fatalf("the replacement was removed:\n%s", c.logs)
			}
		})
	}
	t.Run("foreign-endpoint", func(t *testing.T) {
		dir := fakeDir(t)
		seed(t, dir, "conn."+nw+".someone-elses-dev", "")
		c := runChildIn(t, dir, "TestBouncerChild", env, "", nil)
		if _, err := os.Stat(filepath.Join(dir, "conn."+nw+".someone-elses-dev")); err != nil || c.exited(0) || !strings.Contains(c.out, "bouncer cleanup failed") {
			t.Fatalf("foreign endpoint was disturbed or the leftover was not reported (%v):\n%s", c.err, c.out)
		}
	})
}

//go:build dbtest

package db_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func seed(t *testing.T, dir, file, args string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(args), 0o644); err != nil {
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

// A same-named object of someone else is never removed, for the container and for the network.
func TestBouncerNeverRemovesForeignObjects(t *testing.T) {
	for _, kind := range []string{"ctr", "net"} {
		t.Run(kind, func(t *testing.T) {
			prefix, suffix := "dq-u102-"+mustHex(4), mustHex(3)
			dir := fakeDir(t)
			name := prefix + "-" + suffix
			if kind == "net" {
				name = prefix + "-net-" + suffix
			}
			seed(t, dir, kind+"."+name, "--label draqen-bouncer-run=someone-else --label draqen-testkit=1")
			c := runChildIn(t, dir, []string{"DQ_U102_FAULT=skip", "DQ_U102_SUFFIX=" + suffix, "DRAQEN_TEST_CONTAINER_PREFIX=" + prefix}, "", nil)
			if l := c.left(t); len(l) != 1 || l[0] != kind+"."+name {
				t.Fatalf("foreign %s was removed or something else remains: %v\n%s", kind, l, c.logs)
			}
		})
	}
}

// Partial and ambiguous creation: the network exists although the CLI reported failure, or connect failed, or run failed.
func TestBouncerCleansPartialCreation(t *testing.T) {
	for _, env := range []string{"NETFAIL=ambiguous", "NETFAIL=connect", "RUN=fail"} {
		t.Run(env, func(t *testing.T) {
			c := runChild(t, []string{"DQ_U102_FAULT=fatal", "DRAQEN_TEST_CONTAINER_PREFIX=dq-u102-" + mustHex(4), env}, "", nil)
			if !strings.Contains(c.logs, "network create") || len(c.left(t)) != 0 {
				t.Fatalf("remaining %v\n%s", c.left(t), c.logs)
			}
		})
	}
}

// A creation still in flight when the signal or the timeout arrives: the late record is caught too.
func TestBouncerCleansCreateInFlight(t *testing.T) {
	for _, tc := range []struct {
		name, wait string
		env        []string
		sig        os.Signal
	}{
		{"sigint-late", "pending", []string{"RUN=late"}, os.Interrupt}, {"sigterm-hang", "ctr.*", []string{"RUN=hang"}, syscall.SIGTERM},
		{"timeout-late", "", []string{"RUN=late", "DQ_U102_RUNTO=300ms"}, nil}, {"timeout-hang", "", []string{"RUN=hang", "DQ_U102_RUNTO=300ms"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := append([]string{"DQ_U102_FAULT=skip", "DRAQEN_TEST_CONTAINER_PREFIX=dq-u102-" + mustHex(4)}, tc.env...)
			c := runChild(t, env, tc.wait, tc.sig)
			if tc.sig != nil && !c.signaled(tc.sig.(syscall.Signal)) && !c.exited(130) {
				t.Fatalf("child outcome %v\n%s", c.err, c.out)
			}
			time.Sleep(2 * time.Second)
			if l := c.left(t); len(l) != 0 || !strings.Contains(c.logs, "run -d") {
				t.Fatalf("remaining %v\n%s", l, c.logs)
			}
		})
	}
}

// Removal failures are retried, bounded, and reported; they are never silent.
func TestBouncerCleanupFailureIsRetriedBoundedAndReported(t *testing.T) {
	base := []string{"DQ_U102_FAULT=skip", "DRAQEN_TEST_CONTAINER_PREFIX=dq-u102-" + mustHex(4)}
	c := runChild(t, append(base, "RMFAIL=once"), "", nil)
	if !c.exited(0) || len(c.left(t)) != 0 {
		t.Fatalf("one transient failure must be retried: %v %v\n%s", c.err, c.left(t), c.out)
	}
	for _, mode := range []string{"always", "hang"} {
		c = runChild(t, append(base, "RMFAIL="+mode, "DQ_U102_CLEANTO=1s"), "", nil)
		if c.exited(0) || !strings.Contains(c.out, "bouncer cleanup failed") {
			t.Fatalf("%s: failure not reported: %v\n%s", mode, c.err, c.out)
		}
	}
}

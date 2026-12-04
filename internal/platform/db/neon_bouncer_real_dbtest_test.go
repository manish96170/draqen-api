//go:build dbtest

package db_test

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// TestBouncerRealChild runs the helper against real Docker; DQ_U102_REAL picks the failure injected once the bouncer is up.
func TestBouncerRealChild(t *testing.T) {
	mode := os.Getenv("DQ_U102_REAL")
	if mode == "" {
		t.Skip("child of the real Docker cleanup test")
	}
	d := testkit.NewDB(t)
	afterBouncerStart = func(t *testing.T) {
		if mode == "wait" {
			time.Sleep(time.Minute)
		}
		t.Fatal("injected failure")
	}
	startBouncer(t, d.DSN())
}

func dockerNames(t *testing.T, kind, prefix string) string {
	t.Helper()
	args := []string{"ps", "-a", "--format", "{{.Names}}", "--filter", "name=" + prefix + "-"}
	if kind == "network" {
		args = []string{"network", "ls", "--format", "{{.Name}}", "--filter", "name=" + prefix + "-"}
	}
	out, err := exec.Command("docker", args...).Output()
	if err != nil {
		t.Fatalf("docker %s: %v", kind, err)
	}
	return strings.TrimSpace(string(out))
}

// The card's real check: a failing child, then docker ps -a and docker network ls filtered by the unit's own prefix show nothing.
func TestBouncerRealDockerLeavesNothing(t *testing.T) {
	if err := exec.Command("docker", "version").Run(); err != nil {
		unavailable(t, "docker is not available")
	}
	for _, mode := range []string{"fatal", "wait"} {
		t.Run(mode, func(t *testing.T) {
			prefix := "dq-u102-" + mustHex(4)
			cmd := exec.Command(os.Args[0], "-test.run=^TestBouncerRealChild$", "-test.v")
			cmd.Env = append(os.Environ(), "DQ_U102_REAL="+mode, "DRAQEN_TEST_CONTAINER_PREFIX="+prefix)
			var out strings.Builder
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			if mode == "wait" {
				for i := 0; i < 600 && dockerNames(t, "container", prefix) == ""; i++ {
					time.Sleep(100 * time.Millisecond)
				}
				if dockerNames(t, "container", prefix) == "" || dockerNames(t, "network", prefix) == "" {
					_ = cmd.Process.Kill()
					t.Fatalf("bouncer or network never appeared:\n%s", out.String())
				}
				_ = cmd.Process.Signal(syscall.SIGINT)
			}
			err := cmd.Wait()
			if mode == "fatal" && !strings.Contains(out.String(), "injected failure") {
				t.Fatalf("failure was not reached (%v):\n%s", err, out.String())
			}
			if c, n := dockerNames(t, "container", prefix), dockerNames(t, "network", prefix); c != "" || n != "" {
				t.Fatalf("remaining containers %q networks %q", c, n)
			}
		})
	}
}

//go:build dbtest

package db_test

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

// TestBouncerRealChild runs the helper against real Docker, in front of the Postgres container the parent started. It never starts the
// testkit cluster, so no reaper runs.
func TestBouncerRealChild(t *testing.T) {
	fault := os.Getenv("DQ_U102_REAL")
	if fault == "" {
		t.Skip("child of the real Docker cleanup test")
	}
	afterBouncerStart = injectFault(fault)
	startBouncer(t, os.Getenv("DQ_U102_DSN"))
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

// The card's real check: a failing child and an interrupted child, then docker ps -a and docker network ls filtered by the unit's own
// prefix show nothing. The hook proves the bouncer was created and connected first; the exit status proves which path ran.
func TestBouncerRealDockerLeavesNothing(t *testing.T) {
	if err := exec.Command("docker", "version").Run(); err != nil {
		unavailable(t, "docker is not available")
	}
	for _, mode := range []string{"fatal", "wait"} {
		t.Run(mode, func(t *testing.T) {
			prefix := "dq-u102-" + mustHex(4)
			pg := prefix + "-pg"
			out, err := exec.Command("docker", dockerargs.PGRun(pg, "pw")...).Output()
			id := strings.TrimSpace(string(out))
			if err != nil || !fullID.MatchString(id) {
				t.Fatalf("cannot start postgres: %v", err)
			}
			t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", id).Run() })
			port, err := exec.Command("docker", "port", id, "5432/tcp").Output()
			if err != nil {
				t.Fatal("no postgres port")
			}
			addr := strings.TrimSpace(strings.Split(string(port), "\n")[0])
			env := []string{"DQ_U102_REAL=" + mode, "DRAQEN_TEST_CONTAINER_PREFIX=" + prefix, "DQ_U102_DSN=postgres://postgres:pw@" + addr + "/postgres"}
			var sig os.Signal
			if mode == "wait" {
				sig = syscall.SIGINT
			}
			c := runChildIn(t, t.TempDir(), "TestBouncerRealChild", env, "hook", sig)
			if strings.Contains(c.out, "NOT CREATED") || (mode == "fatal" && (!c.exited(1) || !strings.Contains(c.out, "injected failure"))) || (mode == "wait" && !c.signaled(syscall.SIGINT)) {
				t.Fatalf("unexpected child outcome %v:\n%s", c.err, c.out)
			}
			time.Sleep(time.Second)
			if cn, nn := dockerNames(t, "container", prefix), dockerNames(t, "network", prefix); cn != pg || nn != "" {
				t.Fatalf("remaining containers %q (only %q expected) networks %q", cn, pg, nn)
			}
		})
	}
}

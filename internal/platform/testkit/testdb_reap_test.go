package testkit

import (
	"context"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// M04: a live owner's container is never reaped, however old.
func TestReaperKeepsLiveOwnerAndRemovesDeadOwner(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "no docker")
	}
	start := func(pid int) string {
		name := "dq-reap-" + randHex(4)
		out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name, "--label", labelKey+"=1",
			"--label", labelPID+"="+strconv.Itoa(pid), "--label", labelHost+"="+hostID(),
			"--tmpfs", dockerargs.DataDir, "--entrypoint", "sleep", pgImage, "300").CombinedOutput()
		if err != nil {
			dockerreq.Unavailable(t, "cannot start: %s", firstLine(out))
		}
		t.Cleanup(func() { removeContainer(name) })
		return name
	}
	live := start(os.Getpid())
	c := exec.Command("true")
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	dead := start(c.Process.Pid)
	reapStale()
	if !containerExists(live) {
		t.Error("a container of a live owner was reaped")
	}
	if containerExists(dead) {
		t.Error("a container of a dead owner was kept")
	}
}

func containerExists(name string) bool {
	out, _ := exec.Command("docker", "ps", "-aq", "--filter", "name=^"+name+"$").Output()
	return strings.TrimSpace(string(out)) != ""
}

// M05
func TestSeedProfilesIncludeXL(t *testing.T) {
	for _, p := range []string{"tiny", "small", "large", "xl"} {
		if err := NewSeedRegistry().Run(context.Background(), nil, p, 1); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if err := NewSeedRegistry().Run(context.Background(), nil, "huge", 1); err == nil {
		t.Error("an unknown profile must be rejected")
	}
}

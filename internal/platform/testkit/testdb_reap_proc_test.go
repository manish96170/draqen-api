package testkit

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

func TestOwnerAliveDetectsPidReuse(t *testing.T) {
	start, ok := dockerargs.ProcStart(os.Getpid())
	if !ok {
		t.Skip("ps start time unavailable on this platform")
	}
	label := func(v int64) string { return strconv.FormatInt(v, 10) }
	if !ownerAlive(os.Getpid(), label(start)) {
		t.Error("a live owner whose start matches its label must be alive")
	}
	if !ownerAlive(os.Getpid(), label(start+1)) {
		t.Error("1 s ps rounding must not count as reuse")
	}
	if ownerAlive(os.Getpid(), label(start-3600)) {
		t.Error("a live pid with a different start than recorded is a reused pid")
	}
	if !ownerAlive(os.Getpid(), "") || !ownerAlive(os.Getpid(), "garbage") {
		t.Error("an unknown recorded start must count as alive")
	}
	if ownerAlive(1<<22+777, label(start)) {
		t.Error("a dead pid must not be alive")
	}
}

// A daemon whose clock is hours behind or ahead must not make a live owner look dead: the check uses no daemon timestamp.
func TestLiveOwnerSurvivesDaemonClockSkew(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "no docker")
	}
	st, ok := dockerargs.ProcStart(os.Getpid())
	if !ok {
		t.Skip("ps start time unavailable")
	}
	name := "dq-f42-skew-" + randHex(4)
	startOwned(t, name, append(ownerLabels(os.Getpid()), dockerargs.LabelStart+"="+strconv.FormatInt(st, 10)), "--entrypoint", "sleep", pgImage, "300")
	out := mustOut(t, "docker", "inspect", "-f", "{{.Created}}", name)
	if created, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(out)); err != nil || created.IsZero() {
		t.Fatalf("created %q: %v", out, err)
	}
	reapStale()
	if !containerExists(name) {
		t.Error("live owner reaped")
	}
}

func startOwned(t *testing.T, name string, labels []string, args ...string) {
	t.Helper()
	a := []string{"run", "-d", "--rm", "--name", name}
	for _, l := range labels {
		a = append(a, "--label", l)
	}
	a = append(a, args...)
	out, err := exec.Command("docker", a...).CombinedOutput()
	if err != nil {
		dockerreq.Unavailable(t, "cannot start: %s", firstLine(out))
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", name).Run() })
}

func ownerLabels(pid int) []string {
	return []string{labelKey + "=1", labelPID + "=" + strconv.Itoa(pid), labelHost + "=" + hostID()}
}

func volumeExists(name string) bool {
	out, _ := exec.Command("docker", "volume", "ls", "-q", "--filter", "name="+name).Output()
	return strings.TrimSpace(string(out)) != ""
}

// A second process owns the container: kept while it lives, reaped after it is killed. A foreign container (no label, another prefix,
// and one with another label and a dead pid) survives both runs. The killed run's anonymous volume goes with its container.
func TestReaperWithSecondProcessForeignContainerAndVolume(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "no docker")
	}
	owner := exec.Command("sleep", "300")
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Process.Kill(); _ = owner.Wait() })
	// no --tmpfs: the image VOLUME creates an anonymous volume, the leak the reaper must clean
	mine := "dq-u95-own-" + randHex(4)
	startOwned(t, mine, ownerLabels(owner.Process.Pid), "--entrypoint", "sleep", pgImage, "300")
	vol := strings.TrimSpace(mustOut(t, "docker", "inspect", "-f", `{{range .Mounts}}{{.Name}}{{end}}`, mine))
	if len(vol) != 64 {
		t.Fatalf("expected an anonymous volume, got %q", vol)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "volume", "rm", vol).Run() })
	foreignA := "dq-u95-foreign-" + randHex(4)
	startOwned(t, foreignA, nil, "--entrypoint", "sleep", pgImage, "300")
	foreignB := "dq-u95-other-" + randHex(4)
	startOwned(t, foreignB, []string{"other-tool=1", labelPID + "=" + strconv.Itoa(1<<22+9), labelHost + "=" + hostID()}, "--entrypoint", "sleep", pgImage, "300")

	reapStale()
	if !containerExists(mine) {
		t.Fatal("container of a live second process was reaped")
	}
	_ = owner.Process.Kill()
	_ = owner.Wait()
	reapStale()
	if containerExists(mine) {
		t.Error("container of a killed owner was kept")
	}
	if volumeExists(vol) {
		t.Errorf("anonymous volume %s of the killed run leaked", vol)
	}
	if !containerExists(foreignA) || !containerExists(foreignB) {
		t.Error("a foreign container was removed by the reaper")
	}
}

func mustOut(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return string(out)
}

package testkit

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

// A named volume with a 64-character name is persistent data: the reaper must keep it, and remove only the anonymous one.
func TestRemoveWithVolumesKeepsNamedVolume(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "no docker")
	}
	named := "dq-f42-" + strings.Repeat("a", 57)
	if out, err := exec.Command("docker", "volume", "create", named).CombinedOutput(); err != nil {
		dockerreq.Unavailable(t, "cannot create volume: %s", firstLine(out))
	}
	t.Cleanup(func() { _ = exec.Command("docker", "volume", "rm", named).Run() })
	name := "dq-f42-own-" + randHex(4)
	startOwned(t, name, ownerLabels(os.Getpid()), "-v", named+":/named", "--entrypoint", "sleep", pgImage, "300")
	anon := strings.TrimSpace(mustOut(t, "docker", "inspect", "-f", `{{range .Mounts}}{{if ne .Name "`+named+`"}}{{.Name}}{{end}}{{end}}`, name))
	t.Cleanup(func() { _ = exec.Command("docker", "volume", "rm", anon).Run() })
	if len(anon) != 64 {
		t.Fatalf("expected an anonymous volume, got %q", anon)
	}
	removeWithVolumes(name)
	if containerExists(name) {
		t.Error("container kept")
	}
	if volumeExists(anon) {
		t.Error("anonymous volume of the reaped container leaked")
	}
	if !volumeExists(named) {
		t.Error("named volume was removed")
	}
}

// A docker shim that hangs must not stall reapStale beyond reapTimeout.
func TestReapStaleBoundedWhenDockerHangs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/docker", []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	old := reapTimeout
	reapTimeout = 300 * time.Millisecond
	t.Cleanup(func() { reapTimeout = old })
	begin := time.Now()
	reapStale()
	if d := time.Since(begin); d > 5*time.Second {
		t.Fatalf("reapStale hung for %v", d)
	}
}

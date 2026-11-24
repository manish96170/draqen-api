package dockerargs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const anon = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const namedHex = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

const fakeDocker = `#!/bin/sh
echo "$*" >> "$FAKE_LOG"
case "$1 $2" in
  "volume ls") case "$*" in *dangling=true*) printf '%s\n' ` + anon + ` ` + namedHex + ` plainname;; *) printf '%s\n' ` + anon + ` ` + namedHex + ` plainname;; esac;;
  "volume inspect") for a; do v=$a; done
    if [ "$v" = ` + anon + ` ]; then echo '{"com.docker.volume.anonymous":""}'; else echo null; fi;;
esac
`

func runClean(t *testing.T, confirm string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", filepath.Join(repoRoot(t), "tools/ci/docker-clean-volumes.sh"))
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "FAKE_LOG="+log, "CONFIRM="+confirm)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	b, _ := os.ReadFile(log)
	return string(out), string(b)
}

func TestCleanVolumesDryRunRemovesNothing(t *testing.T) {
	out, log := runClean(t, "")
	if strings.Contains(log, "volume rm") || !strings.Contains(out, "would remove "+anon) || strings.Contains(out, namedHex) {
		t.Fatalf("dry run wrong:\n%s\n%s", out, log)
	}
}

func TestCleanVolumesConfirmKeepsHexNamedVolume(t *testing.T) {
	_, log := runClean(t, "1")
	if !strings.Contains(log, "volume rm "+anon) || strings.Contains(log, "rm "+namedHex) || strings.Contains(log, "plainname\n") && strings.Contains(log, "rm plainname") {
		t.Fatalf("selection wrong:\n%s", log)
	}
}

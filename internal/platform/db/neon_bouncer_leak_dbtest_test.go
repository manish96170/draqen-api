//go:build dbtest

package db_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeDocker records its state as files (ctr.<name>, net.<name>) so a test can assert that nothing remains, without creating real networks.
const fakeDocker = `#!/bin/sh
echo "$*" >> "$FAKE_STATE/log"
for a; do last=$a; done
case "$1 $2" in
  "ps --filter") echo pgfake;;
  "network create") touch "$FAKE_STATE/net.$last";;
  "network rm") rm -f "$FAKE_STATE/net.$last";;
  "rm -fv") rm -f "$FAKE_STATE/ctr.$last";;
  "port "*) echo 127.0.0.1:1;;
  "exec "*) exit 1;;
esac
if [ "$1" = run ]; then while [ "$1" != --name ]; do shift; done; echo "$*" > "$FAKE_STATE/ctr.$2"; fi
exit 0
`

// TestBouncerChild is the body run in a child process by the cleanup tests; DQ_U102_FAULT picks the failure injected after creation.
func TestBouncerChild(t *testing.T) {
	fault := os.Getenv("DQ_U102_FAULT")
	if fault == "" {
		t.Skip("child of the cleanup tests")
	}
	afterBouncerStart = func(t *testing.T) {
		switch fault {
		case "fatal":
			t.Fatal("injected failure")
		case "panic":
			panic("injected panic")
		}
	}
	startBouncer(t, "postgres://u:p@127.0.0.1:5555/db")
}

func runChild(t *testing.T, fault, prefix string, sig os.Signal) (state, logs string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestBouncerChild$")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "FAKE_STATE="+dir, "DQ_U102_FAULT="+fault, "DRAQEN_TEST_CONTAINER_PREFIX="+prefix)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if sig != nil {
		for i := 0; i < 100; i++ { // wait for the container record, then interrupt the readiness loop
			if m, _ := filepath.Glob(filepath.Join(dir, "ctr.*")); len(m) > 0 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		_ = cmd.Process.Signal(sig)
	}
	_ = cmd.Wait()
	left, _ := filepath.Glob(filepath.Join(dir, "*.*"))
	b, _ := os.ReadFile(filepath.Join(dir, "log"))
	return strings.Join(left, " "), string(b)
}

func TestBouncerCleansEveryExitPath(t *testing.T) {
	for _, tc := range []struct {
		name, fault string
		sig         os.Signal
	}{{"fatal", "fatal", nil}, {"panic", "panic", nil}, {"sigint", "wait", os.Interrupt}, {"sigterm", "wait", syscall.SIGTERM}} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := "dq-u102-" + randHex()
			left, logs := runChild(t, tc.fault, prefix, tc.sig)
			if !strings.Contains(logs, "run -d --rm --name "+prefix+"-") || !strings.Contains(logs, "network create --label draqen-testkit=1 "+prefix+"-net-") {
				t.Fatalf("container or network not created with the run prefix:\n%s", logs)
			}
			if !strings.Contains(logs, "--label draqen-testkit=1 --label draqen-testkit-pid=") {
				t.Fatalf("container lacks the testkit labels:\n%s", logs)
			}
			if left != "" {
				t.Fatalf("resources remain: %s\n%s", left, logs)
			}
		})
	}
}

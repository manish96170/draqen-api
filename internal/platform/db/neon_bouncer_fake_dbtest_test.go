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

// TestBouncerChild is the child process of the cleanup tests; DQ_U102_* select the failure to inject and the forced name.
func TestBouncerChild(t *testing.T) {
	fault := os.Getenv("DQ_U102_FAULT")
	if fault == "" {
		t.Skip("child of the cleanup tests")
	}
	if s := os.Getenv("DQ_U102_SUFFIX"); s != "" {
		nameSuffix = func() string { return s }
	}
	if d, err := time.ParseDuration(os.Getenv("DQ_U102_CLEANTO")); err == nil {
		cleanupTimeout = d
	}
	if d, err := time.ParseDuration(os.Getenv("DQ_U102_RUNTO")); err == nil {
		bouncerRunTimeout = d
	}
	afterBouncerStart = func(t *testing.T) {
		switch fault {
		case "fatal":
			t.Fatal("injected failure")
		case "panic":
			panic("injected panic")
		case "wait":
			time.Sleep(time.Minute)
		}
		t.SkipNow()
	}
	startBouncer(t, "postgres://u:p@127.0.0.1:5555/db")
}

type child struct {
	dir, out, logs string
	err            error
}

// runChild runs the child with the fake docker; sig is sent once the file waitFor exists in the state directory.
func runChild(t *testing.T, env []string, waitFor string, sig os.Signal) child {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	return runChildIn(t, dir, env, waitFor, sig)
}

func runChildIn(t *testing.T, dir string, env []string, waitFor string, sig os.Signal) child {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestBouncerChild$")
	cmd.Env = append(append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "FAKE_STATE="+dir), env...)
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if sig != nil {
		for i := 0; i < 200; i++ {
			if m, _ := filepath.Glob(filepath.Join(dir, waitFor)); len(m) > 0 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if err := cmd.Process.Signal(sig); err != nil {
			t.Fatalf("signal child: %v", err)
		}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("child did not finish:\n%s", out.String())
	}
	b, _ := os.ReadFile(filepath.Join(dir, "log"))
	return child{dir: dir, out: out.String(), logs: string(b), err: err}
}

func (c child) left(t *testing.T) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(c.dir, "*.*"))
	var r []string
	for _, f := range m {
		if b := filepath.Base(f); b != "docker" && b != "once" && b != "log" {
			r = append(r, b)
		}
	}
	return r
}

func (c child) exited(code int) bool {
	if code == 0 {
		return c.err == nil
	}
	ee, ok := c.err.(*exec.ExitError)
	return ok && ee.ExitCode() == code
}

func (c child) signaled(s syscall.Signal) bool {
	ee, ok := c.err.(*exec.ExitError)
	if !ok {
		return false
	}
	ws, ok := ee.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == s
}

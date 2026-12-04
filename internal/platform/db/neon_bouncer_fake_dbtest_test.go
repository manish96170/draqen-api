//go:build dbtest

package db_test

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// injectFault is the hook run once the bouncer exists. It first proves from the daemon that both owned objects exist and are connected
// (a distinct fatal failure otherwise, after which the registered cleanups still run and no test accepts the outcome), then writes the marker the parent waits for, then injects the failure.
func injectFault(fault string) func(*testing.T, bouncerRes) {
	return func(t *testing.T, r bouncerRes) {
		_, e1 := dockerBG("inspect", "-f", "{{.Id}}", r.CtrID)
		_, e2 := dockerBG("network", "inspect", "-f", "{{.Id}}", r.NetID)
		eps, _ := dockerBG("network", "inspect", "-f", "{{range .Containers}}{{.Name}} {{end}}", r.NetID)
		if e1 != nil || e2 != nil || !strings.Contains(eps, r.CtrName) || !strings.Contains(eps, r.PgName) {
			t.Fatalf("NOT CREATED OR NOT CONNECTED (inspect %v, network inspect %v, endpoints %q)", e1, e2, eps)
		}
		_ = os.WriteFile(os.Getenv("DQ_U102_MARK"), nil, 0o644)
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
}

// TestBouncerChild is the child process of the cleanup tests; DQ_U102_* select the failure to inject, the forced name and timeouts.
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
	if os.Getenv("DQ_U102_SUB") != "" {
		signal.Notify(make(chan os.Signal, 4), syscall.SIGTERM)
	}
	afterBouncerStart = injectFault(fault)
	startBouncer(t, "postgres://u:p@127.0.0.1:5555/db")
}

type child struct {
	dir, out, logs string
	err            error
}

func runChild(t *testing.T, env []string, waitFor string, sig os.Signal) child {
	t.Helper()
	dir := fakeDir(t)
	return runChildIn(t, dir, "TestBouncerChild", env, waitFor, sig)
}

// runChildIn runs a child test binary (bounded). If sig is set it first waits for the file waitFor in dir and fails if it never appears.
func runChildIn(t *testing.T, dir, run string, env []string, waitFor string, sig os.Signal) child {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^"+run+"$")
	cmd.Env = append(append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "FAKE_STATE="+dir, "DQ_U102_MARK="+filepath.Join(dir, "hook")), env...)
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	if sig != nil {
		for i := 0; ; i++ {
			if m, _ := filepath.Glob(filepath.Join(dir, waitFor)); len(m) > 0 {
				break
			}
			if i > 400 {
				_ = cmd.Process.Kill()
				t.Fatalf("marker %s never appeared:\n%s", waitFor, out.String())
			}
			time.Sleep(50 * time.Millisecond)
		}
		if err := cmd.Process.Signal(sig); err != nil {
			t.Fatalf("signal child: %v", err)
		}
	}
	var err error
	select {
	case err = <-done:
	case <-time.After(90 * time.Second):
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
		if b := filepath.Base(f); b != "docker" && b != "once" && b != "inspected" && b != "inspectedn" && b != "log" && b != "hook" {
			r = append(r, b)
		}
	}
	return r
}

func (c child) exited(code int) bool {
	ee, ok := c.err.(*exec.ExitError)
	return (code == 0 && c.err == nil) || (ok && ee.ExitCode() == code)
}

func (c child) signaled(s syscall.Signal) bool {
	ee, ok := c.err.(*exec.ExitError)
	if !ok {
		return false
	}
	ws, ok := ee.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == s
}

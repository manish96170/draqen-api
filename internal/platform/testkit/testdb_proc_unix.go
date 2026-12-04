//go:build !windows

package testkit

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return true
	}
	// Only ESRCH (Go reports it as ErrProcessDone) proves the process is gone; EPERM means it exists under another user.
	serr := p.Signal(syscall.Signal(0))
	return !errors.Is(serr, syscall.ESRCH) && !errors.Is(serr, os.ErrProcessDone)
}

// watch starts a detached shell that removes the container when this process exits for any reason (kill, Ctrl-C, a missing TestMain).
func watch(name string) {
	script := `while kill -0 ` + strconv.Itoa(os.Getpid()) + ` 2>/dev/null; do sleep 2; done; docker rm -fv ` + name + ` >/dev/null 2>&1`
	cmd := exec.Command("sh", "-c", script) //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	_ = cmd.Start()
}

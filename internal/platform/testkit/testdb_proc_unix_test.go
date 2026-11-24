//go:build !windows

package testkit

import (
	"os"
	"testing"
)

// PID 1 belongs to another user: signal 0 returns EPERM, which proves the process exists, so it must count as alive.
func TestProcessAliveTreatsForeignOwnedProcessAsAlive(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can signal pid 1")
	}
	if !processAlive(1) {
		t.Fatal("EPERM on a live foreign process must not be treated as dead")
	}
}

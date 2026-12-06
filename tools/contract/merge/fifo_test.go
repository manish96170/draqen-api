//go:build unix

package merge

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestFIFOIsRejectedWithoutBlocking(t *testing.T) {
	dir := write(t, map[string]string{"ok.yaml": mod("/x", "get", "getA", "")})
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.yaml"), 0o600); err != nil {
		t.Skip("mkfifo unsupported: ", err)
	}
	done := make(chan Problems, 1)
	go func() { done <- loadErr(t, dir) }()
	select {
	case ps := <-done:
		if len(ps) != 1 || ps[0].Code != CodeInputRejected {
			t.Fatalf("%v", ps)
		}
	case <-time.After(time.Second):
		t.Fatal("Load blocked on a FIFO")
	}
}

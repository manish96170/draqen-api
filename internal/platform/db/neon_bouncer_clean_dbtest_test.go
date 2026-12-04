//go:build dbtest

package db_test

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

// afterBouncerStart is a fault-injection point for the cleanup tests: it runs once the container exists.
var afterBouncerStart func(t *testing.T)

var (
	liveMu   sync.Mutex
	live     []*liveFn
	sigOnce  sync.Once
	sigFatal = []os.Signal{os.Interrupt, syscall.SIGTERM}
)

type liveFn struct {
	once sync.Once
	fn   func()
}

func (l *liveFn) run() { l.once.Do(l.fn) }

// bouncerPrefix is the container and network name prefix: DRAQEN_TEST_CONTAINER_PREFIX when set, else dq-u55 (no trailing hyphen).
func bouncerPrefix() string {
	if p := os.Getenv("DRAQEN_TEST_CONTAINER_PREFIX"); p != "" {
		return p
	}
	return "dq-u55"
}

func randHex() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// bouncerLabels are the testkit reaper labels, so a container left by a killed run is found by the existing reaper.
func bouncerLabels() []string {
	l := []string{"--label", dockerargs.LabelKey + "=1", "--label", dockerargs.LabelPID + "=" + strconv.Itoa(os.Getpid()),
		"--label", dockerargs.LabelHost + "=" + dockerargs.HostID()}
	if st, ok := dockerargs.ProcStart(os.Getpid()); ok {
		l = append(l, "--label", dockerargs.LabelStart+"="+strconv.FormatInt(st, 10))
	}
	return l
}

// guard runs fn when the test ends (return, t.Fatal, panic) and, if the process is interrupted or terminated first, from the signal handler.
// Guards run in reverse registration order and at most once.
func guard(t *testing.T, fn func()) {
	t.Helper()
	l := &liveFn{fn: fn}
	liveMu.Lock()
	live = append(live, l)
	liveMu.Unlock()
	sigOnce.Do(installSignalCleanup)
	t.Cleanup(l.run)
}

func installSignalCleanup() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, sigFatal...)
	go func() {
		sig := <-ch
		liveMu.Lock()
		fns := append([]*liveFn(nil), live...)
		liveMu.Unlock()
		for i := len(fns) - 1; i >= 0; i-- {
			fns[i].run()
		}
		if s, ok := sig.(syscall.Signal); ok {
			os.Exit(128 + int(s))
		}
		os.Exit(130)
	}()
}

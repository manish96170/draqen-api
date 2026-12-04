//go:build dbtest

package db_test

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

// Test hooks: afterBouncerStart injects a failure once the container exists, nameSuffix lets a test force a name collision.
var (
	afterBouncerStart func(t *testing.T)
	nameSuffix        = func() string { return mustHex(6) }
	sigFatal          = []os.Signal{os.Interrupt, syscall.SIGTERM}
)

// guardFn is one cleanup, run at most once successfully; a failed run is retried and reported, never silently dropped.
type guardFn struct {
	mu   sync.Mutex
	done bool
	fn   func() error
}

var sigState struct {
	mu   sync.Mutex
	live []*guardFn
	ch   chan os.Signal
	stop chan struct{}
}

func (g *guardFn) run() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	var err error
	for i := 0; i < 3 && !g.done; i++ {
		if err = g.fn(); err == nil {
			g.done = true
		} else {
			time.Sleep(200 * time.Millisecond)
		}
	}
	if g.done {
		unregister(g)
		return nil
	}
	return err
}

// guard runs fn when the test ends (return, t.Fatal, panic) and, while it is live, from the signal handler.
func guard(t *testing.T, fn func() error) {
	t.Helper()
	g := &guardFn{fn: fn}
	sigState.mu.Lock()
	sigState.live = append(sigState.live, g)
	if sigState.ch == nil {
		sigState.ch, sigState.stop = make(chan os.Signal, 1), make(chan struct{})
		signal.Notify(sigState.ch, sigFatal...)
		go watchSignal(sigState.ch, sigState.stop)
	}
	sigState.mu.Unlock()
	t.Cleanup(func() {
		if err := g.run(); err != nil {
			t.Errorf("bouncer cleanup failed, resources may remain: %v", err)
		}
	})
}

// unregister drops a finished guard and releases the signal handler with the last one.
func unregister(g *guardFn) {
	sigState.mu.Lock()
	defer sigState.mu.Unlock()
	for i, x := range sigState.live {
		if x == g {
			sigState.live = append(sigState.live[:i:i], sigState.live[i+1:]...)
			break
		}
	}
	if len(sigState.live) == 0 && sigState.ch != nil {
		signal.Stop(sigState.ch)
		close(sigState.stop)
		sigState.ch = nil
	}
}

// watchSignal cancels in-flight docker commands, waits for them, removes owned resources, then re-raises the signal with the default
// disposition (a second signal during cleanup is therefore not swallowed).
func watchSignal(ch chan os.Signal, stop chan struct{}) {
	select {
	case <-stop:
		return
	case s := <-ch:
		signal.Stop(ch)
		cancelDocker()
		waitDocker()
		sigState.mu.Lock()
		fns := append([]*guardFn(nil), sigState.live...)
		sigState.mu.Unlock()
		for i := len(fns) - 1; i >= 0; i-- {
			if err := fns[i].run(); err != nil {
				fmt.Fprintf(os.Stderr, "bouncer cleanup on signal failed: %v\n", err)
			}
		}
		if p, err := os.FindProcess(os.Getpid()); err == nil {
			_ = p.Signal(s)
		}
		time.Sleep(time.Second)
		os.Exit(130)
	}
}

// bouncerPrefix is DRAQEN_TEST_CONTAINER_PREFIX when set, else dq-u55 (no trailing hyphen).
func bouncerPrefix() string {
	if p := os.Getenv("DRAQEN_TEST_CONTAINER_PREFIX"); p != "" {
		return p
	}
	return "dq-u55"
}

func mustHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("bouncer helper: no entropy: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// ownLabels mark a resource as created by this run: the testkit reaper labels plus a per-run token that every removal verifies first.
func ownLabels(token string) []string {
	l := []string{"--label", dockerargs.LabelKey + "=1", "--label", dockerargs.LabelPID + "=" + strconv.Itoa(os.Getpid()),
		"--label", dockerargs.LabelHost + "=" + dockerargs.HostID(), "--label", runLabel + "=" + token}
	if st, ok := dockerargs.ProcStart(os.Getpid()); ok {
		l = append(l, "--label", dockerargs.LabelStart+"="+strconv.FormatInt(st, 10))
	}
	return l
}

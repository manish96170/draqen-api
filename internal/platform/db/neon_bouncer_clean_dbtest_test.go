//go:build dbtest

package db_test

import (
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"testing"
	"time"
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
	// handling is set before the in-flight docker commands are cancelled, so a test that sees one of them fail can tell why.
	handling bool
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
		awaitSignalExit()
		if err := g.run(); err != nil {
			t.Errorf("bouncer cleanup failed, resources may remain: %v", err)
		}
	})
}

// awaitSignalExit parks the test goroutine while the signal path is cleaning up: cancelling the docker commands makes the test fail or
// skip at once, and returning would end the process with that status before the handler re-raises the signal (a race the slower runner lost).
func awaitSignalExit() {
	sigState.mu.Lock()
	h := sigState.handling
	sigState.mu.Unlock()
	if h {
		select {}
	}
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

// watchSignal cancels in-flight docker commands, waits for them, removes owned resources, then re-raises the signal (a second signal
// during cleanup is not swallowed, because this handler stops first).
func watchSignal(ch chan os.Signal, stop chan struct{}) {
	select {
	case <-stop:
		return
	case s := <-ch:
		sigState.mu.Lock()
		sigState.handling = true
		sigState.mu.Unlock()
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
		reraise(s)
	}
}

// reraise ends the process with the signal that interrupted it. Other subscribers get one second to act; if the process is still alive the
// handlers for the signal are reset so the default action applies, and only then does it exit with the shell convention 128+n.
func reraise(s os.Signal) {
	p, err := os.FindProcess(os.Getpid())
	if err == nil {
		_ = p.Signal(s)
		time.Sleep(time.Second)
		signal.Reset(s)
		_ = p.Signal(s)
		time.Sleep(time.Second)
	}
	if n, ok := s.(syscall.Signal); ok {
		os.Exit(128 + int(n))
	}
	os.Exit(130)
}

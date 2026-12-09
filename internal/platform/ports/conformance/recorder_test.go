package conformance

import (
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
)

// rec is a T that records failures instead of failing the real test, so a suite can be run against a deliberately broken adapter.
type rec struct {
	mu       sync.Mutex
	dir      string
	failed   bool
	skipped  bool
	msgs     []string
	cleanups []func()
}

func (*rec) Helper()                     {}
func (r *rec) Cleanup(f func())          { r.cleanups = append(r.cleanups, f) }
func (r *rec) TempDir() string           { return r.dir }
func (r *rec) Errorf(f string, a ...any) { r.mark(f, a) }
func (r *rec) Fatalf(f string, a ...any) { r.mark(f, a); runtime.Goexit() }
func (r *rec) Skipf(f string, a ...any) {
	r.mu.Lock()
	r.skipped = true
	r.mu.Unlock()
	runtime.Goexit()
}

func (r *rec) mark(f string, a []any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failed = true
	r.msgs = append(r.msgs, fmt.Sprintf(f, a...))
}

// recRunner runs each case in its own goroutine and keeps the outcome by case name.
type recRunner struct {
	t      *testing.T
	failed map[string]string
	ran    map[string]bool
}

func newRecRunner(t *testing.T) *recRunner {
	return &recRunner{t: t, failed: map[string]string{}, ran: map[string]bool{}}
}

func (rr *recRunner) Run(name string, fn func(T)) {
	r := &rec{dir: rr.t.TempDir()}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			for i := len(r.cleanups) - 1; i >= 0; i-- {
				r.cleanups[i]()
			}
		}()
		fn(r)
	}()
	<-done
	if r.skipped {
		return
	}
	rr.ran[name] = true
	if r.failed {
		rr.failed[name] = strings.Join(r.msgs, "; ")
	}
}

func (rr *recRunner) names() string {
	var n []string
	for k := range rr.failed {
		n = append(n, k)
	}
	sort.Strings(n)
	return strings.Join(n, " | ")
}

// mustFail checks that every named case ran and failed.
func (rr *recRunner) mustFail(want ...string) {
	rr.t.Helper()
	for _, w := range want {
		if !rr.ran[w] {
			rr.t.Errorf("case %q did not run (skipped or misnamed)", w)
		} else if _, ok := rr.failed[w]; !ok {
			rr.t.Errorf("mutation survived: case %q passed; failing cases: %s", w, rr.names())
		}
	}
}

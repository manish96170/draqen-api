package jobs

import (
	"errors"
	"fmt"
	"sync"
)

// ErrRegistryOpen: the Runner refuses a registry that was not sealed, so a handler can never be added while jobs run.
var ErrRegistryOpen = errors.New("jobs: registry is not sealed; call Seal at the end of start-up")

// Reg is the handler registry of one process: an explicit value built at start-up, filled, then sealed. There is no package-level
// registry (a mutable package variable is tenant-global state the lints forbid). Register panics on an empty kind, a nil handler, a second
// handler for a kind or a sealed registry (all start-up mistakes).
type Reg struct {
	mu     sync.RWMutex
	m      map[string]Func
	sealed bool
}

var _ Registry = (*Reg)(nil)

func NewRegistry() *Reg { return &Reg{m: map[string]Func{}} }

func (r *Reg) Register(kind string, h Func) {
	if kind == "" || h == nil {
		panic("jobs: Register needs a kind and a handler")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sealed {
		panic(fmt.Sprintf("jobs: Register(%q) on a sealed registry", kind))
	}
	if _, dup := r.m[kind]; dup {
		panic(fmt.Sprintf("jobs: handler for %q registered twice", kind))
	}
	r.m[kind] = h
}

// Seal ends registration; bootstrap calls it once all modules registered. Idempotent.
func (r *Reg) Seal() {
	r.mu.Lock()
	r.sealed = true
	r.mu.Unlock()
}

// Sealed reports whether Seal was called.
func (r *Reg) Sealed() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.sealed
}

// Lookup returns the handler of kind.
func (r *Reg) Lookup(kind string) (Func, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.m[kind]
	return h, ok
}

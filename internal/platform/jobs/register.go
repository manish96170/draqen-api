package jobs

import (
	"fmt"
	"sync"
)

// Reg is the handler registry; Register panics on an empty kind, a nil handler or a second handler for a kind (a start-up mistake).
type Reg struct {
	mu sync.RWMutex
	m  map[string]Func
}

var _ Registry = (*Reg)(nil)

func NewRegistry() *Reg { return &Reg{m: map[string]Func{}} }

func (r *Reg) Register(kind string, h Func) {
	if kind == "" || h == nil {
		panic("jobs: Register needs a kind and a handler")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.m[kind]; dup {
		panic(fmt.Sprintf("jobs: handler for %q registered twice", kind))
	}
	r.m[kind] = h
}

// Lookup returns the handler of kind.
func (r *Reg) Lookup(kind string) (Func, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.m[kind]
	return h, ok
}

var std = NewRegistry()

// Default is the process-wide registry behind the package-level Register.
func Default() *Reg { return std }

// Register adds a job kind handler to the default registry.
func Register(kind string, h Func) { std.Register(kind, h) }

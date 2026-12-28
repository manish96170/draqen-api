package health

import (
	"context"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"sort"
	"sync"
	"time"
)

// Check probes one component. It returns an error when the component is not usable; the error text is never sent to a client.
type Check func(ctx context.Context) error

// Result is the outcome of one check.
type Result struct {
	Component string
	OK        bool
	LatencyMS int64
}

// Registry holds named checks. Safe for concurrent use.
type Registry struct {
	mu     sync.RWMutex
	checks map[string]Check
	now    func() time.Time
}

// NewRegistry returns an empty registry that measures latency with now (time.Now when nil).
func NewRegistry(now func() time.Time) *Registry {
	if now == nil {
		now = clock.System().Now
	}
	return &Registry{checks: map[string]Check{}, now: now}
}

// Add registers a check; a duplicate or empty name, or a nil check, panics at boot.
func (r *Registry) Add(component string, c Check) {
	if component == "" || c == nil {
		panic("health: a check needs a name and a function")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.checks[component]; dup {
		panic("health: check " + component + " registered twice")
	}
	r.checks[component] = c
}

// Run runs every check, sorted by component name, each under its own timeout.
func (r *Registry) Run(ctx context.Context, timeout time.Duration) []Result {
	r.mu.RLock()
	names := make([]string, 0, len(r.checks))
	for n := range r.checks {
		names = append(names, n)
	}
	r.mu.RUnlock()
	sort.Strings(names)
	out := make([]Result, 0, len(names))
	for _, n := range names {
		out = append(out, r.runOne(ctx, n, timeout))
	}
	return out
}

// RunOne runs the named check; an unknown name is not OK.
func (r *Registry) RunOne(ctx context.Context, component string, timeout time.Duration) Result {
	return r.runOne(ctx, component, timeout)
}

func (r *Registry) runOne(ctx context.Context, name string, timeout time.Duration) Result {
	r.mu.RLock()
	c := r.checks[name]
	r.mu.RUnlock()
	if c == nil {
		return Result{Component: name}
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := r.now()
	err := c(cctx)
	return Result{Component: name, OK: err == nil && cctx.Err() == nil, LatencyMS: r.now().Sub(start).Milliseconds()}
}

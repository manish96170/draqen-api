package testkit

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

var (
	_ router.Registry    = (*Router)(nil)
	_ router.Mux         = (*Mux)(nil)
	_ tenancy.Middleware = (*Tenancy)(nil)
	_ events.Relay       = (*Relay)(nil)
	_ events.Consumer    = (*Consumer)(nil)
	_ ratelimit.Limiter  = (*Limiter)(nil)
	_ bootstrap.Module   = (*Module)(nil)
)

// Router records handlers by operation id; safe for concurrent use.
type Router struct {
	mu sync.Mutex
	h  map[string]router.Handler
}

func (r *Router) Handle(id string, h router.Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.h == nil {
		r.h = map[string]router.Handler{}
	}
	r.h[id] = h
}

// Handler returns the handler registered for id.
func (r *Router) Handler(id string) (router.Handler, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.h[id]
	return h, ok
}

func (r *Router) Mount(router.Mux) {}

type Mux struct{}

func (Mux) Handle(string, http.Handler) {}

// Tenancy resolves every principal to a fixed active workspace.
type Tenancy struct{ WS identity.Workspace }

func (t *Tenancy) Resolve(_ context.Context, p identity.Principal, _ string) (tenancy.Resolution, error) {
	m := identity.Membership{UserID: p.UserID, WorkspaceID: t.WS.ID, Status: "active"}
	return tenancy.Resolution{Workspace: t.WS, Member: m}, nil
}

type Relay struct{}

func (Relay) Run(context.Context) error                         { return nil }
func (Relay) Sweep(context.Context, time.Duration) (int, error) { return 0, nil }
func (Relay) Kick()                                             {}

type Consumer struct{ N, Q string }

func (c *Consumer) Name() string                                  { return c.N }
func (c *Consumer) Queue() string                                 { return c.Q }
func (c *Consumer) Handle(context.Context, events.Envelope) error { return nil }

// Limiter admits everything.
type Limiter struct{}

func (Limiter) Admit(context.Context, ratelimit.Subject, *router.Route, float64) (ratelimit.Result, error) {
	return ratelimit.Result{}, nil
}

func (Limiter) Settle(context.Context, ratelimit.Subject, float64, float64) {}

type Module struct{ N string }

func (m *Module) Name() string                  { return m.N }
func (m *Module) Register(*bootstrap.App) error { return nil }

// Jobs records registered job kinds; safe for concurrent use.
type Jobs struct {
	mu sync.Mutex
	f  map[string]jobs.Func
}

func (j *Jobs) Register(kind string, h jobs.Func) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.f == nil {
		j.f = map[string]jobs.Func{}
	}
	j.f[kind] = h
}

func (j *Jobs) Func(kind string) (jobs.Func, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	f, ok := j.f[kind]
	return f, ok
}

package testkit

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
	"github.com/manish96170/draqen-api/internal/platform/queue"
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
	_ queue.Queue        = (*Queue)(nil)
	_ idempotency.Store  = (*Idempotency)(nil)
	_ ratelimit.Limiter  = (*Limiter)(nil)
	_ bootstrap.Module   = (*Module)(nil)
)

// Router records handlers by operation id.
type Router struct{ H map[string]router.Handler }

func (r *Router) Handle(id string, h router.Handler) {
	if r.H == nil {
		r.H = map[string]router.Handler{}
	}
	r.H[id] = h
}

func (r *Router) Mount(router.Mux) {}

type Mux struct{}

func (Mux) Handle(string, http.Handler) {}

// Tenancy resolves every principal to a fixed active workspace.
type Tenancy struct{ WS tenancy.Workspace }

func (t *Tenancy) Resolve(_ context.Context, p tenancy.Principal, _ string) (tenancy.Resolution, error) {
	return tenancy.Resolution{Workspace: t.WS, Member: tenancy.Membership{UserID: p.UserID, WorkspaceID: t.WS.ID, Status: "active"}}, nil
}

type Relay struct{}

func (Relay) Run(context.Context) error                         { return nil }
func (Relay) Sweep(context.Context, time.Duration) (int, error) { return 0, nil }
func (Relay) Kick()                                             {}

type Consumer struct{ N, Q string }

func (c *Consumer) Name() string                                  { return c.N }
func (c *Consumer) Queue() string                                 { return c.Q }
func (c *Consumer) Handle(context.Context, events.Envelope) error { return nil }

// Queue stores published messages.
type Queue struct{ Published []queue.Message }

func (q *Queue) Publish(_ context.Context, m ...queue.Message) error {
	q.Published = append(q.Published, m...)
	return nil
}

func (q *Queue) Subscribe(context.Context, string, queue.Handler, queue.SubOpts) error { return nil }

// Idempotency owns every key (never replays).
type Idempotency struct{}

func (Idempotency) Begin(context.Context, uuid.UUID, idempotency.CredentialRef, string, string, []byte) (idempotency.Handle, error) {
	return idempotency.Handle{}, nil
}

func (Idempotency) Withhold(context.Context, uuid.UUID, idempotency.CredentialRef, string, string, int) error {
	return nil
}

func (Idempotency) Complete(context.Context, uuid.UUID, idempotency.CredentialRef, string, string, idempotency.Stored) error {
	return nil
}

func (Idempotency) Release(context.Context, uuid.UUID, idempotency.CredentialRef, string, string) error {
	return nil
}

// Limiter admits everything.
type Limiter struct{}

func (Limiter) Admit(context.Context, ratelimit.Subject, *router.Route, float64) (ratelimit.Result, error) {
	return ratelimit.Result{}, nil
}

func (Limiter) Settle(context.Context, ratelimit.Subject, float64, float64) {}

type Module struct{ N string }

func (m *Module) Name() string                  { return m.N }
func (m *Module) Register(*bootstrap.App) error { return nil }

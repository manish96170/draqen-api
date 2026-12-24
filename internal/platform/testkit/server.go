package testkit

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// ServerOptions: Routes and Handlers as router.NewRegistry and Registry.Handle; Auth and Tenancy as AuthMW and TenancyMW; Middleware runs after
// tenancy (idempotency, entitlement, a real rate limit) through Deps.Middleware; the auth proofs of guardMW are always in place, and the
// rate-limit proof comes from an OpenGate that admits everything (the guard now needs a metered route, B08).
type ServerOptions struct {
	Routes     []router.Route
	Handlers   map[string]router.Handler
	Auth       router.AuthOptions
	Tenancy    router.TenancyOptions
	Middleware []router.Middleware
	// Idempotency, when set, wires the replay middleware of the routes that are Idempotent (nil keeps the server without it).
	Idempotency *router.IdempotencyConfig
}

// Server is an httptest.Server around the real router chain with the fake Authenticator, WorkspaceResolver and MemberLookup, a fake clock
// frozen at Epoch and deterministic ids (F00 section 11). Unapproved exports: ServerOptions, Server, NewServer, Result.
type Server struct {
	*Actors
	Clock *Clock
	URL   string
	http  *httptest.Server
}

type captureMux struct{ h http.Handler }

func (m *captureMux) Handle(_ string, h http.Handler) { m.h = h }

// NewServer boots the chain; any boot error fails the test. The server closes at test end.
func NewServer(t testing.TB, o ServerOptions) *Server {
	t.Helper()
	clk := NewEpochClock()
	s := &Server{Clock: clk, Actors: &Actors{Authn: &Authenticator{}, Workspaces: &WorkspaceResolver{}, Members: &MemberLookup{}, next: NewIDs(1, clk)}}
	d := router.Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Clock: clk}
	svc, err := tenancy.NewService(s.Workspaces, s.Members, clk)
	if err != nil {
		t.Fatal(err)
	}
	am, err := router.AuthMW(d, s.Authn, o.Auth)
	if err != nil {
		t.Fatal(err)
	}
	tm, err := router.TenancyMW(d, svc, o.Tenancy)
	if err != nil {
		t.Fatal(err)
	}
	rm, err := router.RateLimitMW(d, OpenGate{})
	if err != nil {
		t.Fatal(err)
	}
	d.Middleware = append([]router.Middleware{am, tm, rm}, o.Middleware...)
	d.Idempotency = o.Idempotency
	reg, err := router.NewRegistry(o.Routes, d)
	if err != nil {
		t.Fatal(err)
	}
	for id, h := range o.Handlers {
		reg.Handle(id, h)
	}
	m := &captureMux{}
	reg.Mount(m)
	s.http = httptest.NewServer(m.h)
	t.Cleanup(s.http.Close)
	s.URL = s.http.URL
	return s
}

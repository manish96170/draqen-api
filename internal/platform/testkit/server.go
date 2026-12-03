package testkit

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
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

// Result is a decoded response.
type Result struct {
	Status int
	Header http.Header
	Body   []byte
}

// JSON decodes the body into v.
func (r Result) JSON(t testing.TB, v any) {
	t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		t.Fatalf("testkit: response body is not JSON: %v", err)
	}
}

// Do sends one request as actor (the zero TestActor sends no credential) and, for any status >= 400, asserts the problem schema of
// 12-api-conventions section 7: content type application/problem+json, type, code, message, status equal to the HTTP status, request_id.
// body is nil, raw bytes or string, or any value marshalled as JSON.
func (s *Server) Do(t testing.TB, a TestActor, method, path string, body any) Result {
	t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	case string:
		rd = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, s.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.Token != "" {
		req.Header.Set("Authorization", a.Token)
	}
	if a.Workspace.Slug != "" {
		req.Header.Set("X-Draqen-Workspace", a.Workspace.Slug)
	}
	resp, err := s.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	res := Result{Status: resp.StatusCode, Header: resp.Header, Body: raw}
	if res.Status >= 400 {
		assertProblem(t, res)
	}
	return res
}

func assertProblem(t testing.TB, r Result) {
	t.Helper()
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Errorf("testkit: error response %d has content type %q, want application/problem+json", r.Status, ct)
	}
	var p struct {
		Type      string `json:"type"`
		Code      string `json:"code"`
		Message   string `json:"message"`
		Status    int    `json:"status"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(r.Body, &p); err != nil {
		t.Errorf("testkit: error body is not a problem document: %v", err)
		return
	}
	if p.Type == "" || p.Code == "" || p.Message == "" || p.RequestID == "" || p.Status != r.Status {
		t.Errorf("testkit: problem document incomplete or status mismatch (http %d): %+v", r.Status, p)
	}
}

// OpenGate is a router.RateGate that admits every request and adds no header.
type OpenGate struct{}

func (OpenGate) Admit(context.Context, *router.Request) (router.Admission, error) {
	return router.Admission{}, nil
}

func (OpenGate) Settle(context.Context, *router.Request, router.Admission, int) http.Header {
	return nil
}

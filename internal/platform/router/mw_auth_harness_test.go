package router_test

import (
	"context"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

var updateU09 = flag.Bool("update-u09", false, "rewrite U09 golden files")

type amux struct{ h http.Handler }

func (m *amux) Handle(_ string, h http.Handler) { m.h = h }

var (
	wsA, wsB, wsC = uuid.New(), uuid.New(), uuid.New()
	u1, u2        = uuid.New(), uuid.New()
	authRoutes    = []router.Route{
		{Method: "GET", Pattern: "/v1/things", OperationID: "listThings", Auth: "bearer"},
		{Method: "POST", Pattern: "/v1/things", OperationID: "createThing", Auth: "bearer"},
		{Method: "GET", Pattern: "/v1/health", OperationID: "health", Auth: "public"},
		{Method: "GET", Pattern: "/v1/billing", OperationID: "billing", Auth: "bearer"},
		{Method: "GET", Pattern: "/v1/admin", OperationID: "admin", Auth: "instance"},
		{Method: "POST", Pattern: "/v1/hook", OperationID: "hook", Auth: "signed"},
		{Method: "GET", Pattern: "/v1/odd", OperationID: "odd", Auth: "weird"},
	}
)

type fix struct {
	authn *testkit.Authenticator
	ws    *testkit.WorkspaceResolver
	mem   *testkit.MemberLookup
	clk   *clock.FakeClock
	seen  *reqctx.Actor
	opts  router.AuthOptions
	tOpts router.TenancyOptions
}

func newFix() *fix {
	f := &fix{authn: &testkit.Authenticator{}, ws: &testkit.WorkspaceResolver{}, mem: &testkit.MemberLookup{}, clk: clock.Fake(time.Unix(1_800_000_000, 0))}
	f.ws.Add(identity.Workspace{ID: wsA, Slug: "alpha", Status: "active"})
	f.ws.Add(identity.Workspace{ID: wsB, Slug: "beta", Status: "suspended"})
	f.ws.Add(identity.Workspace{ID: wsC, Slug: "gamma", Status: "active"})
	exp := f.clk.Now().Add(-time.Hour)
	for _, m := range []identity.Membership{
		{UserID: u1, WorkspaceID: wsA, Status: "active", MemberType: "internal"},
		{UserID: u1, WorkspaceID: wsB, Status: "active", MemberType: "internal"},
		{UserID: u1, WorkspaceID: wsC, Status: "active", MemberType: "internal", ExpiresAt: &exp},
		{UserID: u2, WorkspaceID: wsA, Status: "suspended", MemberType: "internal"},
	} {
		f.mem.Add(m)
	}
	p := func(kind string, realm string, ws uuid.UUID) router.AuthResult {
		return router.AuthResult{Status: "ok", P: &identity.Principal{UserID: u1, ActiveWorkspaceID: ws, Realm: realm, Credential: reqctx.Credential{Kind: kind, ID: uuid.NewString()}}}
	}
	f.authn.Set("session-a", p("session", "workspace", wsA))
	f.authn.Set("session-none", p("session", "workspace", uuid.Nil))
	f.authn.Set("key-a", p("api_key", "workspace", wsA))
	f.authn.Set("key-b", p("api_key", "workspace", wsB))
	f.authn.Set("key-none", p("api_key", "workspace", uuid.Nil))
	f.authn.Set("inst", p("session", "instance", uuid.Nil))
	va := p("session", "workspace", wsA)
	va.ViewAsID = uuid.New()
	f.authn.Set("viewas", va)
	f.authn.Set("odd-realm", p("session", "", wsA))
	f.authn.Set("odd-kind", p("mystery", "workspace", wsA))
	f.authn.Set("no-principal", router.AuthResult{Status: "ok"})
	f.authn.Set("nil-user", router.AuthResult{Status: "ok", P: &identity.Principal{Realm: "workspace", Credential: reqctx.Credential{Kind: "session"}}})
	f.authn.Set("banned", router.AuthResult{Status: "forbidden", Reason: "secret-reason"})
	return f
}

func (f *fix) handler(t testing.TB) http.Handler {
	t.Helper()
	d := router.Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Clock: f.clk}
	svc, err := tenancy.NewService(f.ws, f.mem, f.clk)
	if err != nil {
		t.Fatal(err)
	}
	am, err := router.AuthMW(d, f.authn, f.opts)
	if err != nil {
		t.Fatal(err)
	}
	tm, err := router.TenancyMW(d, svc, f.tOpts)
	if err != nil {
		t.Fatal(err)
	}
	d.Middleware = []router.Middleware{am, tm}
	return f.mount(t, d)
}

func (f *fix) mount(t testing.TB, d router.Deps) http.Handler {
	s, err := router.NewRegistry(authRoutes, d)
	if err != nil {
		t.Fatal(err)
	}
	h := func(ctx context.Context, r *router.Request) (*router.Response, error) {
		a, _ := reqctx.ActorFrom(ctx)
		f.seen = &a
		if !reflect.DeepEqual(a, r.Actor) {
			t.Errorf("ctx actor %+v differs from request actor %+v", a, r.Actor)
		}
		return router.JSON(200, map[string]string{"ok": "1"}), nil
	}
	for _, rt := range authRoutes {
		s.Handle(rt.OperationID, h)
	}
	m := &amux{}
	s.Mount(m)
	return m.h
}

func call(h http.Handler, method, path, token, workspace string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("X-Request-Id", "req-1")
	if token != "" {
		r.Header.Set("Authorization", token)
	}
	if workspace != "" {
		r.Header.Set("X-Draqen-Workspace", workspace)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func goldenU09(t *testing.T, name string, got []byte) {
	t.Helper()
	p := "testdata/" + name + ".golden.json"
	if *updateU09 {
		if err := os.WriteFile(p, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(want)) != strings.TrimSpace(string(got)) {
		t.Fatalf("%s mismatch\nwant %s\ngot  %s", name, want, got)
	}
}

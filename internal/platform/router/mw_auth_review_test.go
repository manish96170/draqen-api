package router_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

func quiet() router.Deps { return router.Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))} }

// R-B01: a protected or signed route is denied when the auth or tenancy middleware is missing, whatever the boot code wired.
func TestFailClosedWithoutMiddleware(t *testing.T) {
	f := newFix()
	svc, _ := tenancy.NewService(f.ws, f.mem, f.clk)
	d := quiet()
	am, _ := router.AuthMW(d, f.authn, router.AuthOptions{Signed: func(context.Context, *router.Request) error { return nil }})
	tm, _ := router.TenancyMW(d, svc, router.TenancyOptions{})
	for name, mws := range map[string][]router.Middleware{"none": nil, "tenancy only": {tm}, "auth only": {am}} {
		d := quiet()
		d.Middleware = mws
		h := f.mount(t, d)
		for _, c := range []struct{ method, path, token string }{{"GET", "/v1/things", ""}, {"GET", "/v1/things", "key-a"}, {"POST", "/v1/hook", ""}, {"GET", "/v1/admin", "inst"}} {
			if w := call(h, c.method, c.path, c.token, ""); w.Code == 200 {
				if name == "auth only" && c.path == "/v1/hook" {
					continue
				}
				t.Errorf("%s: %s %s token %q served 200", name, c.method, c.path, c.token)
			}
		}
	}
	if w := call(f.mount(t, quiet()), "GET", "/v1/health", "", ""); w.Code != 200 {
		t.Errorf("public route %d", w.Code)
	}
}

// R-B02: a foreign and an unknown slug answer byte-identically and neither is looked up.
func TestForeignAndUnknownSlugUniform(t *testing.T) {
	f := newFix()
	h := f.handler(t)
	a, b := call(h, "GET", "/v1/things", "key-a", "gamma"), call(h, "GET", "/v1/things", "key-a", "does-not-exist")
	if a.Body.String() != b.Body.String() || a.Code != 403 || a.Header().Get("Content-Type") != b.Header().Get("Content-Type") {
		t.Fatalf("foreign %s; unknown %s", a.Body, b.Body)
	}
	if n := f.ws.Calls(); n != 2 {
		t.Fatalf("resolver calls %d, want one per request", n)
	}
	s1, s2 := call(h, "GET", "/v1/things", "session-none", "gamma"), call(h, "GET", "/v1/things", "session-none", "does-not-exist")
	if s1.Body.String() != s2.Body.String() {
		t.Fatalf("session: foreign %s; unknown %s", s1.Body, s2.Body)
	}
}

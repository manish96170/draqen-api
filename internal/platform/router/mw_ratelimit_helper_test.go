package router_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

type openGate struct{}

func (openGate) Admit(context.Context, *router.Request) (router.Admission, error) {
	return router.Admission{}, nil
}

func (openGate) Settle(context.Context, *router.Request, router.Admission, int) http.Header {
	return nil
}

// rateMW is the rate-limit middleware of the auth fixtures: the guard denies a protected route that was not metered (B08).
func rateMW(t testing.TB, d router.Deps) router.Middleware {
	t.Helper()
	m, err := router.RateLimitMW(d, openGate{})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// B08: omitting the rate-limit middleware cannot open a protected route.
func TestProtectedRouteWithoutRateLimitMWIsDenied(t *testing.T) {
	f := newFix()
	d := quiet()
	svc, _ := tenancy.NewService(f.ws, f.mem, f.clk)
	am, _ := router.AuthMW(d, f.authn, router.AuthOptions{})
	tm, _ := router.TenancyMW(d, svc, router.TenancyOptions{})
	d.Middleware = []router.Middleware{am, tm}
	if w := call(f.mount(t, d), "GET", "/v1/things", "key-a", ""); w.Code != 401 || f.seen != nil {
		t.Fatalf("unmetered protected route served: %d", w.Code)
	}
}

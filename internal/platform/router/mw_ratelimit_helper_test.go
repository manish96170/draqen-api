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

// R2-B07: a route with an entitlement is denied when EntitlementMW was omitted, even with auth, tenancy and rate limiting in place.
func TestEntitlementRouteWithoutEntitlementMWIsDenied(t *testing.T) {
	f := newFix()
	d := quiet()
	svc, _ := tenancy.NewService(f.ws, f.mem, f.clk)
	am, _ := router.AuthMW(d, f.authn, router.AuthOptions{})
	tm, _ := router.TenancyMW(d, svc, router.TenancyOptions{})
	routes := append([]router.Route(nil), authRoutes...)
	for i := range routes {
		routes[i].Entitlement = "rules"
	}
	for name, withEnt := range map[string]bool{"omitted": false, "installed": true} {
		d.Middleware = []router.Middleware{am, tm, rateMW(t, d)}
		if withEnt {
			em, err := router.EntitlementMW(d, entEngine(t, map[string]string{"rules": "true"}), router.EntitlementOptions{})
			if err != nil {
				t.Fatal(err)
			}
			d.Middleware = append(d.Middleware, em)
		}
		s, err := router.NewRegistry(routes, d)
		if err != nil {
			t.Fatal(err)
		}
		for _, rt := range routes {
			s.Handle(rt.OperationID, func(context.Context, *router.Request) (*router.Response, error) { return router.JSON(200, "ok"), nil })
		}
		m := &amux{}
		s.Mount(m)
		w := call(m.h, "GET", "/v1/things", "key-a", "")
		if (w.Code == 200) != withEnt {
			t.Errorf("%s: status %d", name, w.Code)
		}
	}
}

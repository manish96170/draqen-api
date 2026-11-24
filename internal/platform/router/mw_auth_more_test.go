package router_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestExpiryBoundary(t *testing.T) {
	f := newFix()
	exp := f.clk.Now().Add(time.Minute)
	f.mem.Add(identity.Membership{UserID: u1, WorkspaceID: wsA, Status: "active", MemberType: "internal", ExpiresAt: &exp})
	h := f.handler(t)
	if w := call(h, "GET", "/v1/things", "key-a", ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	f.clk.Advance(time.Minute)
	if w := call(h, "GET", "/v1/things", "key-a", ""); w.Code != 403 {
		t.Fatalf("at expiry: %d", w.Code)
	}
}

func TestForeignMembershipRefused(t *testing.T) {
	f := newFix()
	f.mem.Add(identity.Membership{UserID: u2, WorkspaceID: wsA, Status: "active", MemberType: "internal"})
	svc := &swap{in: f.mem}
	svc.out = identity.Membership{UserID: u2, WorkspaceID: wsA, Status: "active", MemberType: "internal"}
	s, _ := tenancy.NewService(f.ws, svc, f.clk)
	_, err := s.Resolve(context.Background(), identity.Principal{UserID: u1, Realm: "workspace", ActiveWorkspaceID: wsA}, "")
	if !errors.Is(err, tenancy.ErrForbidden) {
		t.Fatalf("got %v", err)
	}
}

type swap struct {
	in  tenancy.MemberLookup
	out identity.Membership
}

func (s *swap) Member(context.Context, uuid.UUID, uuid.UUID) (identity.Membership, error) {
	return s.out, nil
}

type lyingResolver struct{ res tenancy.Resolution }

func (l lyingResolver) Resolve(context.Context, identity.Principal, string) (tenancy.Resolution, error) {
	return l.res, nil
}

func TestMiddlewareRechecksResolver(t *testing.T) {
	for name, res := range map[string]tenancy.Resolution{
		"nil workspace":     {Member: identity.Membership{UserID: u1, MemberType: "internal"}},
		"foreign member":    {Workspace: identity.Workspace{ID: wsA, Status: "active"}, Member: identity.Membership{UserID: u2, WorkspaceID: wsA, MemberType: "internal"}},
		"other workspace":   {Workspace: identity.Workspace{ID: wsC, Status: "active"}, Member: identity.Membership{UserID: u1, WorkspaceID: wsC, MemberType: "internal"}},
		"member in another": {Workspace: identity.Workspace{ID: wsA, Status: "active"}, Member: identity.Membership{UserID: u1, WorkspaceID: wsC, MemberType: "internal"}},
		"no member type":    {Workspace: identity.Workspace{ID: wsA, Status: "active"}, Member: identity.Membership{UserID: u1, WorkspaceID: wsA}},
	} {
		f := newFix()
		d := router.Deps{}
		am, _ := router.AuthMW(d, f.authn, router.AuthOptions{})
		tm, _ := router.TenancyMW(d, lyingResolver{res}, router.TenancyOptions{})
		d.Middleware = []router.Middleware{am, tm, rateMW(t, d)}
		if w := call(f.mount(t, d), "GET", "/v1/things", "key-a", ""); w.Code != 403 {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
}

func TestNilDependenciesAreBootErrors(t *testing.T) {
	if _, err := router.AuthMW(router.Deps{}, nil, router.AuthOptions{}); err == nil {
		t.Error("nil Authenticator accepted")
	}
	if _, err := router.TenancyMW(router.Deps{}, nil, router.TenancyOptions{}); err == nil {
		t.Error("nil tenancy accepted")
	}
	if _, err := tenancy.NewService(nil, &testkit.MemberLookup{}, nil); err == nil {
		t.Error("nil resolver accepted")
	}
	if _, err := tenancy.NewService(&testkit.WorkspaceResolver{}, nil, nil); err == nil {
		t.Error("nil lookup accepted")
	}
}

func TestTenancyWithoutAuthIsRefused(t *testing.T) {
	f := newFix()
	svc, _ := tenancy.NewService(f.ws, f.mem, f.clk)
	d := router.Deps{}
	tm, _ := router.TenancyMW(d, svc, router.TenancyOptions{})
	d.Middleware = []router.Middleware{tm}
	if w := call(f.mount(t, d), "GET", "/v1/things", "key-a", ""); w.Code != 401 || f.seen != nil {
		t.Fatalf("got %d", w.Code)
	}
}

func TestChainPlacement(t *testing.T) {
	var order []string
	mk := func(n string) router.Middleware {
		return func(next router.Handler) router.Handler {
			return func(ctx context.Context, r *router.Request) (*router.Response, error) {
				order = append(order, n)
				return next(ctx, r)
			}
		}
	}
	base := len(router.Chain(router.Deps{}))
	if got := len(router.Chain(router.Deps{Middleware: []router.Middleware{mk("a"), mk("b")}})); got != base+2 {
		t.Fatalf("chain %d want %d", got, base+2)
	}
	f := newFix()
	call(f.mount(t, router.Deps{Middleware: []router.Middleware{mk("a"), mk("b")}}), "GET", "/v1/health", "", "")
	if strings.Join(order, "") != "ab" {
		t.Fatalf("order %v", order)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("nil middleware accepted")
		}
	}()
	router.Chain(router.Deps{Middleware: []router.Middleware{nil}})
}

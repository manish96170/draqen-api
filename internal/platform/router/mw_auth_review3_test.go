package router_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// R-M04: a blocked view-as write is denied whether or not the counter hook works; a missing hook is a boot error when view-as is on.
func TestViewAsCounterContract(t *testing.T) {
	f := newFix()
	if w := call(f.handler(t), "POST", "/v1/things", "viewas", ""); w.Code != 403 {
		t.Errorf("nil hook: %d", w.Code)
	}
	f.opts.ViewAsBlocked = func(context.Context, uuid.UUID) error { return errors.New("db down") }
	if w := call(f.handler(t), "POST", "/v1/things", "viewas", ""); w.Code != 403 {
		t.Errorf("failing hook: %d", w.Code)
	}
	if _, err := router.AuthMW(quiet(), f.authn, router.AuthOptions{ViewAsEnabled: true}); err == nil {
		t.Error("view-as enabled without hook accepted")
	}
}

// R-M05: a typed-nil dependency is a boot error.
func TestTypedNilRejected(t *testing.T) {
	var a *testkit.Authenticator
	var w *testkit.WorkspaceResolver
	var m *testkit.MemberLookup
	var tm *tenancy.Service
	if _, err := router.AuthMW(quiet(), a, router.AuthOptions{}); err == nil {
		t.Error("authenticator")
	}
	if _, err := router.TenancyMW(quiet(), tm, router.TenancyOptions{}); err == nil {
		t.Error("tenancy")
	}
	if _, err := tenancy.NewService(w, &testkit.MemberLookup{}, nil); err == nil {
		t.Error("workspace resolver")
	}
	if _, err := tenancy.NewService(&testkit.WorkspaceResolver{}, m, nil); err == nil {
		t.Error("member lookup")
	}
}

// R-M06: only allowlisted reasons become a code; other text is dropped.
func TestForbiddenReasonAllowlist(t *testing.T) {
	f := newFix()
	f.authn.Set("ban", router.AuthResult{Status: "forbidden", Reason: "account_banned"})
	h := f.handler(t)
	if w := call(h, "GET", "/v1/things", "ban", ""); w.Code != 403 || !contains(w.Body.String(), `"account_banned"`) {
		t.Errorf("ban: %d %s", w.Code, w.Body)
	}
	if w := call(h, "GET", "/v1/things", "banned", ""); contains(w.Body.String(), "secret-reason") || !contains(w.Body.String(), `"forbidden"`) {
		t.Errorf("arbitrary reason: %s", w.Body)
	}
}

// R-N01: the fakes are race-free and hand out copies.
func TestFakesRaceAndAliasing(t *testing.T) {
	a := &testkit.Authenticator{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 500; i++ {
			a.SetErr(errors.New("unavailable"))
		}
	}()
	for i := 0; i < 500; i++ {
		_, _ = a.Authenticate(context.Background(), router.AuthRequest{})
	}
	<-done
	a.SetErr(nil)
	a.Set("x", router.AuthResult{Status: "ok", P: &identity.Principal{Credential: reqctx.Credential{Scopes: []string{"read"}}}})
	r1, _ := a.Authenticate(context.Background(), router.AuthRequest{Authorization: "x"})
	r1.P.Credential.Scopes[0] = "admin"
	r1.P.UserID = u1
	if r2, _ := a.Authenticate(context.Background(), router.AuthRequest{Authorization: "x"}); r2.P.Credential.Scopes[0] != "read" || r2.P.UserID != uuid.Nil {
		t.Fatalf("stored result changed: %+v", r2.P)
	}
}

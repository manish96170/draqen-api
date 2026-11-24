package router_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// R-M01: the boundary re-checks membership status, expiry and member type of any tenancy.Middleware.
func TestBoundaryRechecksMember(t *testing.T) {
	f := newFix()
	exp := f.clk.Now()
	for name, m := range map[string]identity.Membership{
		"suspended": {Status: "suspended", MemberType: "internal"}, "pending": {Status: "pending", MemberType: "internal"},
		"expired": {Status: "active", MemberType: "internal", ExpiresAt: &exp}, "bad type": {Status: "active", MemberType: "alien"},
	} {
		m.UserID, m.WorkspaceID = u1, wsA
		d := quiet()
		d.Clock = f.clk
		am, _ := router.AuthMW(d, f.authn, router.AuthOptions{})
		tm, _ := router.TenancyMW(d, lyingResolver{tenancy.Resolution{Workspace: identity.Workspace{ID: wsA, Status: "active"}, Member: m}}, router.TenancyOptions{})
		d.Middleware = []router.Middleware{am, tm, rateMW(t, d)}
		if w := call(f.mount(t, d), "GET", "/v1/things", "key-a", ""); w.Code != 403 {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
}

// R-M02: a valid credential on an unknown auth mode is refused before the authenticator is called.
func TestUnknownAuthModeRefused(t *testing.T) {
	f := newFix()
	if w := call(f.handler(t), "GET", "/v1/odd", "key-a", ""); w.Code == 200 || len(f.authn.Calls()) != 0 {
		t.Fatalf("status %d, authenticator calls %d", w.Code, len(f.authn.Calls()))
	}
}

// R-M03: the actor carries the validated identity of the credential.
func TestActorIdentity(t *testing.T) {
	grantor, app, sess := u1, uuid.New(), uuid.New()
	mk := func(kind, mode string, behalf uuid.UUID) router.AuthResult {
		return router.AuthResult{Status: "ok", Audience: "api", ActorMode: mode, OnBehalfOf: behalf, ActorID: app, SessionID: sess,
			P: &identity.Principal{UserID: u1, ActiveWorkspaceID: wsA, Realm: "workspace", Credential: reqctx.Credential{Kind: kind, ID: "not-a-uuid"}}}
	}
	f := newFix()
	f.authn.Set("o-user", mk("oauth", "user", grantor))
	f.authn.Set("o-app", mk("oauth", "app", uuid.Nil))
	f.authn.Set("o-bad", mk("oauth", "user", uuid.New()))
	f.authn.Set("o-none", mk("oauth", "", uuid.Nil))
	f.authn.Set("sess", mk("session", "", uuid.Nil))
	noID := mk("api_key", "", uuid.Nil)
	noID.ActorID = uuid.Nil
	f.authn.Set("k-noid", noID)
	noSess := mk("session", "", uuid.Nil)
	noSess.SessionID = uuid.Nil
	f.authn.Set("s-nosess", noSess)
	h := f.handler(t)
	for tok, code := range map[string]int{"o-user": 200, "o-app": 200, "o-bad": 401, "o-none": 401, "sess": 200, "k-noid": 401, "s-nosess": 401} {
		if w := call(h, "GET", "/v1/things", tok, ""); w.Code != code {
			t.Errorf("%s: %d", tok, w.Code)
		}
	}
	call(h, "GET", "/v1/things", "o-user", "")
	if a := *f.seen; a.ActorType != "app" || a.OnBehalfOf != grantor || a.ActorID != app {
		t.Errorf("oauth user actor %+v", a)
	}
	call(h, "GET", "/v1/things", "o-app", "")
	if a := *f.seen; a.OnBehalfOf != uuid.Nil || a.ActorID != app {
		t.Errorf("oauth app actor %+v", a)
	}
	call(h, "GET", "/v1/things", "sess", "")
	if f.seen.SessionID != sess {
		t.Errorf("session id %+v", f.seen)
	}
}

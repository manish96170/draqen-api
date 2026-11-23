package authz_test

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func personas2() []persona {
	d := func(name string, m func(*authz.ActorSnapshot, *reqctx.Actor, *env), want string) persona {
		return persona{name: name, base: rDev, mt: "internal", mod: m, want: want}
	}
	o := func(name string, base uuid.UUID, m func(*authz.ActorSnapshot, *reqctx.Actor, *env), want string) persona {
		return persona{name: name, base: base, mt: "internal", mod: m, want: want}
	}
	return []persona{
		d("key read scope", key("read"), "ok cred cred cred ok cred cred cred nog ok cred cred"),
		d("key write scope", key("write"), "ok ok nog ok ok cred nog ok nog ok nog nog"),
		o("key admin scope owner", rOwner, key("admin"), boss),
		o("key without scopes", rOwner, key(), "cred cred cred cred cred cred cred cred nog cred cred cred"),
		o("key team restriction miss", rAdmin, func(s *authz.ActorSnapshot, a *reqctx.Actor, e *env) {
			key("admin")(s, a, e)
			a.Credential.TeamRestriction = []uuid.UUID{tm9}
		}, "cred cred cred cred cred cred cred cred nog cred cred cred"),
		o("key team restriction hit", rAdmin, func(s *authz.ActorSnapshot, a *reqctx.Actor, e *env) {
			key("admin")(s, a, e)
			a.Credential.TeamRestriction = []uuid.UUID{tm1}
		}, boss),
		o("unknown credential kind", rOwner, func(_ *authz.ActorSnapshot, a *reqctx.Actor, _ *env) { a.Credential.Kind = "magic" },
			"cred cred cred cred cred cred cred cred nog cred cred cred"),
		d("api key actor with session kind", func(_ *authz.ActorSnapshot, a *reqctx.Actor, _ *env) { a.ActorType = "api_key" },
			"cred cred cred cred cred cred cred cred nog cred cred cred"),
		d("view-as intersect admin", viewAs(id(801)), "ok vaw vaw vaw nog vaw vaw vaw nog ok vaw vaw"),
		d("view-as without admin", func(s *authz.ActorSnapshot, a *reqctx.Actor, e *env) {
			a.ViewAsID = id(990)
		}, "cred vaw vaw vaw cred vaw vaw vaw nog cred vaw vaw"),
		{"system actor", rDev, "internal", func(_ *authz.ActorSnapshot, a *reqctx.Actor, e *env) {
			*a = reqctx.Actor{WorkspaceID: wsID, MemberType: "internal", ActorType: "system"}
		}, "ok ok ok ok ok ok ok ok nog ok ok ok"},
		o("member type claim forged", rView, func(_ *authz.ActorSnapshot, a *reqctx.Actor, _ *env) { a.MemberType = "customer" },
			"ok nog nog nog ok nog nog ok nog ok nog nog"),
	}
}

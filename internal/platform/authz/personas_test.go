package authz_test

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type env struct {
	team          uuid.UUID
	wsOff, setOff bool
	entOff        []string
	system        bool
}

type persona struct {
	name string
	base uuid.UUID
	mt   string
	mod  func(*authz.ActorSnapshot, *reqctx.Actor, *env)
	want string // 12 columns, see columns in table_test.go
}

func more(a *authz.ActorSnapshot, x ...authz.Assignment) { a.Assignments = append(a.Assignments, x...) }

func key(scopes ...string) func(*authz.ActorSnapshot, *reqctx.Actor, *env) {
	return func(_ *authz.ActorSnapshot, a *reqctx.Actor, _ *env) {
		a.ActorType, a.Credential = "api_key", reqctx.Credential{Kind: "api_key", ID: "k", Scopes: scopes}
	}
}

func viewAs(admin uuid.UUID) func(*authz.ActorSnapshot, *reqctx.Actor, *env) {
	return func(_ *authz.ActorSnapshot, a *reqctx.Actor, _ *env) { a.ViewAsID, a.OnBehalfOf = id(990), admin }
}

var (
	past   = t0.Add(-time.Hour)
	future = t0.Add(time.Hour)
	staff  = "ok ok nog ok ok nog nog ok nog ok nog nog"
	boss   = "ok ok ok ok ok ok ok ok nog ok nog nog"
	frozen = "sus sus sus sus sus sus sus sus nog sus sus sus"
)

func personas() []persona {
	elev := func(r uuid.UUID, scope string, sid uuid.UUID, exp *time.Time) func(*authz.ActorSnapshot, *reqctx.Actor, *env) {
		return func(s *authz.ActorSnapshot, _ *reqctx.Actor, _ *env) {
			a := asg(r, scope, sid)
			a.ExpiresAt = exp
			more(s, a)
		}
	}
	dev := func(name string, m func(*authz.ActorSnapshot, *reqctx.Actor, *env), want string) persona {
		return persona{name: name, base: rDev, mt: "internal", mod: m, want: want}
	}
	return []persona{
		{"owner", rOwner, "internal", nil, boss},
		{"admin instance admin", rAdmin, "internal", func(_ *authz.ActorSnapshot, a *reqctx.Actor, _ *env) { a.IsInstanceAdmin = true },
			"ok ok ok ok ok ok ok ok ok ok nog nog"},
		dev("developer", nil, staff),
		{"viewer", rView, "internal", nil, "ok nog nog nog ok nog nog ok nog ok nog nog"},
		{"lead", rLead, "internal", nil, "ok ok nog ok ok nog ok ok nog ok nog nog"},
		{"lead setting off", rLead, "internal", func(_ *authz.ActorSnapshot, _ *reqctx.Actor, e *env) { e.setOff = true },
			"ok ok nog ok ok nog set ok nog ok nog nog"},
		{"lead rules entitlement off", rLead, "internal", func(_ *authz.ActorSnapshot, _ *reqctx.Actor, e *env) { e.entOff = []string{"rules"} },
			"ok ok nog ok ok nog ent ok nog ok nog nog"},
		{"admin custom_roles off", rAdmin, "internal", func(_ *authz.ActorSnapshot, _ *reqctx.Actor, e *env) { e.entOff = []string{"custom_roles"} },
			"ok ok ok ok ok ent ok ok nog ok nog nog"},
		dev("suspended user", func(s *authz.ActorSnapshot, _ *reqctx.Actor, _ *env) { s.UserStatus = "suspended" }, frozen),
		dev("removed member", func(s *authz.ActorSnapshot, _ *reqctx.Actor, _ *env) { s.Status = "removed" }, frozen),
		dev("expired membership", func(s *authz.ActorSnapshot, _ *reqctx.Actor, _ *env) { s.ExpiresAt = &past }, frozen),
		dev("inactive workspace", func(_ *authz.ActorSnapshot, _ *reqctx.Actor, e *env) { e.wsOff = true },
			"wsi wsi wsi wsi wsi wsi wsi wsi nog wsi wsi wsi"),
		{"customer same org", rCust, "customer", nil, "ok ok ceil ok ceil ceil ceil ok nog nog nog ceil"},
		{"customer other org", rCust, "customer", func(s *authz.ActorSnapshot, _ *reqctx.Actor, _ *env) { s.CustomerID = cus9 },
			"ok nog ceil ok ceil ceil ceil ok nog nog nog ceil"},
		{"guest", rGuest, "guest", nil, "ok ceil ceil ok ceil ceil ceil ok nog nog nog ceil"},
		{"customer holding internal role", rCust, "customer", func(s *authz.ActorSnapshot, _ *reqctx.Actor, _ *env) { more(s, asg(rAdmin, "workspace", uuid.Nil)) },
			"ok ok ceil ok ceil ceil ceil ok nog nog nog ceil"},
		dev("expired elevation", elev(rAdmin, "workspace", uuid.Nil, &past), staff),
		dev("active elevation", elev(rAdmin, "workspace", uuid.Nil, &future), boss),
		dev("team scope other team", elev(rAdmin, "team", tm2, nil), staff),
		dev("team scope ancestor no inherit", elev(rAdmin, "team", tm0, nil), staff),
		dev("team scope ancestor inherit", func(s *authz.ActorSnapshot, a *reqctx.Actor, e *env) {
			e.team = tm3
			elev(rAdmin, "team", tm0, nil)(s, a, e)
		}, boss),
		dev("team scope self", elev(rAdmin, "team", tm1, nil), boss),
		dev("project scope match", elev(rAdmin, "project", prj1, nil), boss),
		dev("project scope other", elev(rAdmin, "project", prj2, nil), staff),
		dev("customer scope match", elev(rAdmin, "customer", cus1, nil), boss),
		dev("label scope match", elev(rAdmin, "label", lbl1, nil), boss),
		dev("label deny on read", elev(rDL, "workspace", uuid.Nil, nil), "deny ok nog ok ok nog nog ok nog nog nog nog"),
		dev("qa assignment", elev(rQA, "workspace", uuid.Nil, nil), "ok ok nog ok ok nog nog ok nog ok nog ok"),
		dev("qa in denied group", func(s *authz.ActorSnapshot, a *reqctx.Actor, e *env) {
			elev(rQA, "workspace", uuid.Nil, nil)(s, a, e)
			s.GroupIDs = []uuid.UUID{grpX}
		}, "ok ok nog ok ok nog nog ok nog ok nog deny"),
		dev("closes field edit", elev(rSev, "workspace", uuid.Nil, nil), "ok ok nog ok ok nog nog ok nog ok ok nog"),
		dev("no delete child role", func(s *authz.ActorSnapshot, _ *reqctx.Actor, _ *env) { s.BaseRoleID = rNodel },
			"ok deny nog ok ok nog nog ok nog ok nog nog"),
	}
}

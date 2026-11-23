package router_test

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type authCase struct {
	name, method, path, token, ws string
	want                          int
	reason, code                  string
	setup                         func(*fix)
}

func authCases() []authCase {
	return []authCase{
		{name: "01 public skips auth", method: "GET", path: "/v1/health", want: 200},
		{name: "02 missing credential", method: "GET", path: "/v1/things", want: 401, code: "unauthenticated"},
		{name: "03 unknown credential", method: "GET", path: "/v1/things", token: "nope", want: 401},
		{name: "04 workspace from token", method: "GET", path: "/v1/things", token: "key-a", want: 200},
		{name: "05 workspace from header slug", method: "GET", path: "/v1/things", token: "session-none", ws: "alpha", want: 200},
		{name: "06 workspace from header uuid", method: "GET", path: "/v1/things", token: "session-a", ws: wsA.String(), want: 200},
		{name: "07 no workspace anywhere", method: "GET", path: "/v1/things", token: "session-none", want: 400, code: "validation_failed"},
		{name: "08 key header uuid mismatch", method: "GET", path: "/v1/things", token: "key-a", ws: wsC.String(), want: 403, reason: "workspace_mismatch"},
		{name: "09 key header slug mismatch", method: "GET", path: "/v1/things", token: "key-a", ws: "gamma", want: 403, reason: "workspace_mismatch"},
		{name: "10 key without workspace", method: "GET", path: "/v1/things", token: "key-none", ws: "alpha", want: 403, reason: "workspace_mismatch"},
		{name: "11 session not a member", method: "GET", path: "/v1/things", token: "session-a", ws: "nope", want: 403},
		{name: "12 expired membership", method: "GET", path: "/v1/things", token: "session-a", ws: "gamma", want: 403},
		{name: "13 suspended workspace", method: "GET", path: "/v1/things", token: "key-b", want: 403, reason: "workspace_suspended"},
		{name: "14 suspended but allow-listed", method: "GET", path: "/v1/billing", token: "key-b", want: 200,
			setup: func(f *fix) { f.tOpts.SuspendedOK = []string{"billing"} }},
		{name: "15 suspended not allow-listed", method: "GET", path: "/v1/billing", token: "key-b", want: 403, reason: "workspace_suspended"},
	}
}

func realmCases() []authCase {
	return []authCase{
		{name: "16 instance route", method: "GET", path: "/v1/admin", token: "inst", ws: "alpha", want: 200},
		{name: "17 workspace realm on instance route", method: "GET", path: "/v1/admin", token: "session-a", want: 403},
		{name: "18 instance realm on workspace route", method: "GET", path: "/v1/things", token: "inst", ws: "alpha", want: 403},
		{name: "19 view-as read", method: "GET", path: "/v1/things", token: "viewas", want: 200},
		{name: "20 view-as write", method: "POST", path: "/v1/things", token: "viewas", want: 403, reason: "view_as_write_blocked"},
		{name: "21 signed without verifier", method: "POST", path: "/v1/hook", want: 401},
		{name: "22 signed with verifier", method: "POST", path: "/v1/hook", want: 200,
			setup: func(f *fix) { f.opts.Signed = func(context.Context, *router.Request) error { return nil } }},
		{name: "23 signed verifier fails", method: "POST", path: "/v1/hook", want: 401,
			setup: func(f *fix) {
				f.opts.Signed = func(context.Context, *router.Request) error { return errors.New("bad") }
			}},
		{name: "24 unknown auth mode needs auth", method: "GET", path: "/v1/odd", want: 401},
		{name: "25 ok without principal", method: "GET", path: "/v1/things", token: "no-principal", want: 401},
		{name: "26 ok with nil user", method: "GET", path: "/v1/things", token: "nil-user", want: 401},
		{name: "27 unknown realm", method: "GET", path: "/v1/things", token: "odd-realm", want: 401},
		{name: "28 unknown credential kind", method: "GET", path: "/v1/things", token: "odd-kind", want: 401},
		{name: "29 authenticator forbids", method: "GET", path: "/v1/things", token: "banned", want: 403},
	}
}

func errorCases() []authCase {
	return []authCase{
		{name: "30 authenticator error", method: "GET", path: "/v1/things", token: "key-a", want: 503,
			setup: func(f *fix) { f.authn.SetErr(errors.New("dsn=postgres://SECRET-MARKER")) }},
		{name: "31 resolver error", method: "GET", path: "/v1/things", token: "key-a", want: 503,
			setup: func(f *fix) { f.ws.SetErr(errors.New("SECRET-MARKER")) }},
		{name: "32 member lookup error", method: "GET", path: "/v1/things", token: "key-a", want: 503,
			setup: func(f *fix) { f.mem.SetErr(errors.New("SECRET-MARKER")) }},
		{name: "33 inactive member", method: "GET", path: "/v1/things", token: "session-a", ws: "alpha", want: 403,
			setup: func(f *fix) {
				f.mem.Add(identity.Membership{UserID: u1, WorkspaceID: wsA, Status: "suspended", MemberType: "internal"})
			}},
	}
}

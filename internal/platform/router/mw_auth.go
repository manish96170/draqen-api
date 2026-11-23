package router

import (
	"context"
	"errors"
	"net/http"
	"net/netip"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type principalKey struct{}

func principalFrom(ctx context.Context) (identity.Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(identity.Principal)
	return p, ok
}

var authModes = map[AuthMode]bool{"": true, "bearer": true, "public": true, "signed": true, "instance": true}

// AuthMW (6) authenticates every route except "public"; a missing credential, an unknown mode or a malformed result is refused (fail
// closed). A nil or typed-nil Authenticator is a boot error. A view-as session may only GET. guardMW denies a protected route this layer did
// not pass, so omitting it from Deps.Middleware cannot open a route.
func AuthMW(d Deps, a Authenticator, o AuthOptions) (Middleware, error) {
	if isNil(a) {
		return nil, errors.New("router: AuthMW needs an Authenticator")
	}
	if o.ViewAsEnabled && o.ViewAsBlocked == nil {
		return nil, errors.New("router: AuthMW with view-as needs the ViewAsBlocked hook")
	}
	mints := map[string]bool{}
	for _, id := range o.MintsSecret {
		mints[id] = true
	}
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			deny := func(err error) (*Response, error) { return problemResponse(d, r, err), nil }
			switch {
			case r.Route == nil:
				return deny(apperr.New(apperr.CodeInternal, ""))
			case r.Route.Auth == "public":
				return next(ctx, r)
			case r.Route.Auth == "signed":
				if o.Signed == nil || o.Signed(ctx, r) != nil {
					return deny(apperr.New(apperr.CodeUnauthenticated, ""))
				}
				return next(context.WithValue(ctx, signedKey{}, true), r)
			case r.Header.Get("Authorization") == "":
				return deny(apperr.New(apperr.CodeUnauthenticated, ""))
			case !authModes[r.Route.Auth]:
				return deny(apperr.New(apperr.CodeInternal, ""))
			}
			ip, _ := netip.ParseAddr(r.Meta.IP)
			res, err := a.Authenticate(ctx, AuthRequest{Authorization: r.Header.Get("Authorization"), WorkspaceHint: r.Header.Get("X-Draqen-Workspace"),
				Client: r.Meta.Origin.Client, UserAgent: r.Meta.UserAgent, IP: ip, OperationID: r.Route.OperationID, Mode: r.Route.Auth})
			p := res.P
			switch {
			case err != nil:
				return deny(apperr.New(apperr.CodeServiceUnavailable, ""))
			case res.Status == "forbidden":
				if c, ok := forbiddenReasons[res.Reason]; ok {
					return deny(apperr.New(c, ""))
				}
				return deny(apperr.New(apperr.CodeForbidden, ""))
			case res.Status != "ok" || p == nil || p.UserID == uuid.Nil || (p.Realm != "workspace" && p.Realm != "instance") || actorTypes[p.Credential.Kind] == "":
				return deny(apperr.New(apperr.CodeUnauthenticated, ""))
			}
			act, err := checkResult(res, r, mints)
			if err != nil {
				return deny(err)
			}
			if res.ViewAsID != uuid.Nil && r.Method != http.MethodGet {
				viewAsBlocked(ctx, d, r, o, res.ViewAsID)
				e := apperr.New(apperr.CodeForbidden, "")
				e.Extensions = map[string]any{"reason": "view_as_write_blocked"}
				return deny(e)
			}
			r.Actor = act
			ctx = context.WithValue(reqctx.WithActor(ctx, act), principalKey{}, *p)
			return next(ctx, r)
		}
	}, nil
}

func checkResult(res AuthResult, r *Request, mints map[string]bool) (reqctx.Actor, error) {
	act, valid := actorFrom(res)
	if !valid {
		return act, apperr.New(apperr.CodeUnauthenticated, "")
	}
	return act, credentialErr(res, res.P.Credential.Kind, r.Route.OperationID, endpointClass(r.Route.Pattern), mints)
}

func viewAsBlocked(ctx context.Context, d Deps, r *Request, o AuthOptions, id uuid.UUID) {
	if o.ViewAsBlocked == nil {
		d.log().ErrorContext(ctx, "router: view-as write blocked, no hook to count it", "request_id", r.Meta.RequestID)
	} else if o.ViewAsBlocked(ctx, id) != nil {
		d.log().ErrorContext(ctx, "router: view-as blocked write was not counted", "request_id", r.Meta.RequestID)
	}
}

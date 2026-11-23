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

// AuthRequest is what the Authenticator sees (F01 8.2 shape, reduced). Authenticator, AuthRequest, AuthResult and AuthOptions are not in F00
// 2.2 as Go (it names identity.Authenticator with no signature): unapproved, owner question.
type AuthRequest struct {
	Authorization, WorkspaceHint, Client, UserAgent string
	IP                                              netip.Addr
	OperationID                                     string
	Mode                                            AuthMode
}

// AuthResult: Status is "ok", "unauthenticated" or "forbidden". Anything else, or ok without a principal, is a 401. ViewAsID is the view-as
// session the credential belongs to (uuid.Nil when none); IsInstanceAdmin comes from the principal realm only.
type AuthResult struct {
	Status, Reason string
	P              *identity.Principal
	ViewAsID       uuid.UUID
}

type Authenticator interface {
	Authenticate(ctx context.Context, r AuthRequest) (AuthResult, error)
}

// AuthOptions: Signed verifies a "signed" edge route (HMAC or bearer secret); without it every signed route is refused. ViewAsBlocked is the
// hook of 01 that counts a blocked view-as write.
type AuthOptions struct {
	Signed        func(ctx context.Context, r *Request) error
	ViewAsBlocked func(ctx context.Context, viewAs uuid.UUID)
}

type principalKey struct{}

func principalFrom(ctx context.Context) (identity.Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(identity.Principal)
	return p, ok
}

var actorTypes = map[string]reqctx.ActorType{"session": "user", "api_key": "api_key", "oauth": "app", "app_user": "app", "share_link": "share_link"}

// AuthMW (6) authenticates every route except "public"; a missing credential, an unknown mode or a malformed result is a 401 (fail closed).
// A nil Authenticator is a boot error. A view-as session may only GET.
func AuthMW(d Deps, a Authenticator, o AuthOptions) (Middleware, error) {
	if a == nil {
		return nil, errors.New("router: AuthMW needs an Authenticator")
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
				return next(ctx, r)
			case r.Header.Get("Authorization") == "":
				return deny(apperr.New(apperr.CodeUnauthenticated, ""))
			}
			ip, _ := netip.ParseAddr(r.Meta.IP)
			res, err := a.Authenticate(ctx, AuthRequest{Authorization: r.Header.Get("Authorization"), WorkspaceHint: r.Header.Get("X-Draqen-Workspace"),
				Client: r.Meta.Origin.Client, UserAgent: r.Meta.UserAgent, IP: ip, OperationID: r.Route.OperationID, Mode: r.Route.Auth})
			p := res.P
			switch {
			case err != nil:
				return deny(apperr.New(apperr.CodeServiceUnavailable, ""))
			case res.Status == "forbidden":
				return deny(apperr.New(apperr.CodeForbidden, ""))
			case res.Status != "ok" || p == nil || p.UserID == uuid.Nil || (p.Realm != "workspace" && p.Realm != "instance") || actorTypes[p.Credential.Kind] == "":
				return deny(apperr.New(apperr.CodeUnauthenticated, ""))
			case res.ViewAsID != uuid.Nil && r.Method != http.MethodGet:
				if o.ViewAsBlocked != nil {
					o.ViewAsBlocked(ctx, res.ViewAsID)
				}
				e := apperr.New(apperr.CodeForbidden, "")
				e.Extensions = map[string]any{"reason": "view_as_write_blocked"}
				return deny(e)
			}
			act := reqctx.Actor{UserID: p.UserID, ActorType: actorTypes[p.Credential.Kind], ActorID: p.UserID, Credential: p.Credential,
				ViewAsID: res.ViewAsID, IsInstanceAdmin: p.Realm == "instance"}
			if act.ActorType != "user" {
				act.ActorID, _ = uuid.Parse(p.Credential.ID)
			}
			r.Actor = act
			ctx = context.WithValue(reqctx.WithActor(ctx, act), principalKey{}, *p)
			return next(ctx, r)
		}
	}, nil
}

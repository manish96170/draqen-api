package router

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

type (
	signedKey    struct{}
	tenantKey    struct{}
	rateKey      struct{}
	entKey       struct{}
	idemProofKey struct{}
)

// guardMW sits after Deps.Middleware and before the handler. AuthMW, TenancyMW and RateLimitMW (B08: a bearer or instance route is never served unmetered) leave an unexported proof in the context; a protected
// route that reaches the guard without it (middleware omitted, mis-ordered or replaced) is denied, so the chain fails closed by construction
// whatever the boot code wires. public needs nothing; signed needs a passed verifier; bearer and instance need auth and tenancy.
func guardMW(d Deps) Middleware {
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			if r.Route == nil {
				return problemResponse(d, r, apperr.New(apperr.CodeInternal, "")), nil
			}
			if claims(r.Route) && ctx.Value(idemProofKey{}) != true {
				d.log().ErrorContext(ctx, "router: idempotent route reached the handler chain without IdempotencyMW", "operation", r.Route.OperationID)
				return problemResponse(d, r, apperr.New(apperr.CodeInternal, "")), nil
			}
			var ok bool
			switch _, hasP := principalFrom(ctx); r.Route.Auth {
			case "public":
				return next(ctx, r)
			case "signed":
				ok = ctx.Value(signedKey{}) == true
			case "bearer", "", "instance":
				ok = hasP && ctx.Value(tenantKey{}) == true && ctx.Value(rateKey{}) == true &&
					(r.Route.Entitlement == "" || ctx.Value(entKey{}) == true)
			}
			if !ok {
				d.log().ErrorContext(ctx, "router: protected route reached the handler chain without auth, tenancy, rate limiting and (when the route has an entitlement) the entitlement check", "operation", r.Route.OperationID)
				return problemResponse(d, r, apperr.New(apperr.CodeUnauthenticated, "")), nil
			}
			return next(ctx, r)
		}
	}
}

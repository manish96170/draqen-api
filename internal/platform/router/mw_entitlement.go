package router

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

// UsageReader is the narrow consumer-side view of the usage meter. usage.Buffered.UsedChecked satisfies it; the frozen Meter.Used does not
// (it hides a read error as MaxInt64), so the middleware never takes a Meter.
type UsageReader interface {
	UsedChecked(ctx context.Context, ws uuid.UUID, metric, dim string) (int64, error)
}

// EntitlementLimit says which usage counter measures the limit entitlement key.
type EntitlementLimit struct{ Metric, Dimension string }

// EntitlementOptions: Limits is keyed by entitlement key. A route whose key has an entry is also checked against its limit.
type EntitlementOptions struct {
	Limits map[string]EntitlementLimit
	Usage  UsageReader
}

// EntitlementMW (9) denies a route whose x-entitlement is off for the workspace (apperr entitlement_required with extensions.feature,
// 403 or 402 by the Policy). A key listed in Limits is a limit or quota entitlement: it is checked with CheckLimit only (Check is for
// booleans) and denies when the used count plus this request exceeds the limit. A failed usage
// read denies with 503: it never allows. A route with an entitlement but no workspace is refused. Nil service, or Limits without a
// UsageReader, is a boot error.
func EntitlementMW(d Deps, e entitlements.Service, o EntitlementOptions) (Middleware, error) {
	if isNil(e) || (len(o.Limits) > 0 && isNil(o.Usage)) {
		return nil, errors.New("router: EntitlementMW needs an entitlements.Service and, for limits, a UsageReader")
	}
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			if r.Route == nil || r.Route.Entitlement == "" {
				return next(ctx, r)
			}
			key, ws := r.Route.Entitlement, r.Actor.WorkspaceID
			deny := func(err error) (*Response, error) { return problemResponse(d, r, err), nil }
			if ws == uuid.Nil {
				return deny(apperr.New(apperr.CodeForbidden, ""))
			}
			lim, isLimit := o.Limits[key]
			if !isLimit {
				if err := e.Check(ctx, ws, key); err != nil {
					return deny(err)
				}
			} else {
				used, err := o.Usage.UsedChecked(ctx, ws, lim.Metric, lim.Dimension)
				if err != nil {
					return deny(apperr.New(apperr.CodeServiceUnavailable, ""))
				}
				if err := e.CheckLimit(ctx, ws, key, used, 1); err != nil {
					return deny(err)
				}
			}
			return next(context.WithValue(ctx, entKey{}, true), r)
		}
	}, nil
}

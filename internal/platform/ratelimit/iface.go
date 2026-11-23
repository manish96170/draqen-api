package ratelimit

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type SubjectKind string // "user","app_user","oauth_app","ip","ui"

type Subject struct {
	Kind      SubjectKind
	ID        string
	Workspace uuid.UUID
}

// EndpointResult backs X-RateLimit-Endpoint-* when an endpoint limit applies.
type EndpointResult struct {
	Limit, Remaining, ResetMS int64
}

type Result struct {
	RequestsLimit, RequestsRemaining, RequestsResetMS       int64 // reset: UTC epoch ms
	ComplexityLimit, ComplexityRemaining, ComplexityResetMS int64
	Complexity                                              float64 // X-Complexity of this request
	Endpoint                                                *EndpointResult
}

// Cost is the request cost accumulator that lives in reqctx.Meta (alias: avoids the import cycle).
type Cost = reqctx.Cost

type Limiter interface {
	// Admit returns apperr RateLimited (429, Retry-After) or CostExceeded (429; estimate > 10,000 or bucket empty).
	Admit(ctx context.Context, s Subject, route *router.Route, estimate float64) (Result, error)
	// Settle refunds or charges the difference after the handler; flushes batched deltas.
	Settle(ctx context.Context, s Subject, actual float64, estimate float64)
}

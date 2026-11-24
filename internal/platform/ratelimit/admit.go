package ratelimit

import (
	"context"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type dim struct {
	key       BucketKey
	cost, cap float64
	enforce   bool
}

func endpointName(r *router.Route) string { return r.Method + " " + r.Pattern }

func (e *Engine) dims(s Subject, route *router.Route, ef effective, estimate float64, factor float64) []dim {
	mk := func(name string, cost, capacity float64, enforce bool) dim {
		return dim{BucketKey{s.Workspace, s.Kind, s.ID, name}, cost, capacity * factor, enforce}
	}
	rq, cx := "requests", "complexity"
	if ef.keyScoped {
		rq, cx = keyDim(rq, s.KeyID), keyDim(cx, s.KeyID)
	}
	d := []dim{mk(rq, 1, float64(ef.lim.Requests), true)}
	if ef.lim.Complexity > 0 {
		d = append(d, mk(cx, estimate, float64(ef.lim.Complexity), e.cfg.EnforceComplexity))
	}
	if n, ok := ef.endpoints[endpointName(route)]; ok {
		d = append(d, mk("endpoint:"+endpointName(route), 1, float64(n), true))
	}
	if a := e.cfg.Aggregate; a.Requests > 0 && s.Workspace != uuid.Nil && s.Kind != "ip" && s.Kind != "ui" {
		agg := math.Min(float64(a.Requests)*ef.mult, maxLimit) * factor
		d = append(d, dim{BucketKey{s.Workspace, KindAggregate, s.Workspace.String(), "requests"}, 1, agg, true})
	}
	return d
}

// factor is 1 normally and 0.5 for API-key and OAuth subjects after FailOpenFor of store failure; until then they fail open (RULE-47:
// <= 60 s, with the ratelimit.store_failopen metric; unauthenticated traffic fails closed for the whole outage, see Admit).
func (e *Engine) factor(ctx context.Context, k SubjectKind, now time.Time) float64 {
	e.mu.Lock()
	fail := e.failAt
	e.mu.Unlock()
	if fail.IsZero() || !persistedKind(k) {
		return 1
	}
	if now.Sub(fail) >= e.cfg.FailOpenFor {
		return 0.5
	}
	e.count(ctx, "ratelimit.store_failopen")
	return 1
}

func (e *Engine) deny(ctx context.Context, res Result, code apperr.Code, retry time.Duration, kind SubjectKind) (Result, error) {
	err := apperr.New(code, "")
	err.Retry = retry
	e.count(ctx, "ratelimit.denied", obs.Dim{Key: "code", Value: string(code)}, obs.Dim{Key: "kind", Value: string(kind)})
	return res, err
}

func (e *Engine) Admit(ctx context.Context, s Subject, route *router.Route, estimate float64) (Result, error) {
	now := e.clk.Now()
	if route == nil {
		return Result{}, apperr.New(apperr.CodeInternal, "")
	}
	ef, ok, err := e.effective(ctx, s, now)
	if err != nil {
		return e.deny(ctx, Result{}, apperr.CodeServiceUnavailable, 5*time.Second, s.Kind)
	}
	if !ok || s.Kind == "ip" && e.unhealthy() {
		return e.deny(ctx, Result{}, apperr.CodeRateLimited, time.Minute, s.Kind)
	}
	over := math.IsNaN(estimate) || math.IsInf(estimate, 0) || estimate < 0 || estimate > MaxRequestCost
	if over {
		estimate = 0
	}
	if !over {
		e.warm(ctx, e.dims(s, route, ef, estimate, 1))
	}
	dims := e.dims(s, route, ef, estimate, e.factor(ctx, s.Kind, now))
	res, code, retry := e.run(s, dims, now, !over)
	res.Complexity = estimate
	switch {
	case over:
		err := apperr.New(apperr.CodeCostExceeded, "")
		err.Extensions = map[string]any{"max_cost": MaxRequestCost}
		e.count(ctx, "ratelimit.denied", obs.Dim{Key: "code", Value: string(apperr.CodeCostExceeded)})
		return res, err
	case code != "":
		return e.deny(ctx, res, code, retry, s.Kind)
	}
	return res, nil
}

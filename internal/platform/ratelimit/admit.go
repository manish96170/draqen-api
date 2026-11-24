package ratelimit

import (
	"context"
	"math"
	"strings"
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
	d := []dim{mk("requests", 1, float64(ef.lim.Requests), true)}
	if ef.lim.Complexity > 0 {
		d = append(d, mk("complexity", estimate, float64(ef.lim.Complexity), e.cfg.EnforceComplexity))
	}
	if n, ok := ef.endpoints[endpointName(route)]; ok {
		d = append(d, mk("endpoint:"+endpointName(route), 1, float64(n), true))
	}
	if a := e.cfg.Aggregate; a.Requests > 0 && s.Workspace != uuid.Nil && s.Kind != "ip" {
		d = append(d, dim{BucketKey{s.Workspace, KindAggregate, s.Workspace.String(), "requests"}, 1, float64(a.Requests) * factor, true})
	}
	return d
}

// factor is 1 normally and 0.5 for API-key and OAuth subjects after FailOpenFor of store failure (RULE-47); until then they fail open.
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
	ef, ok := e.effective(ctx, s, now)
	if !ok {
		return e.deny(ctx, Result{}, apperr.CodeRateLimited, time.Minute, s.Kind)
	}
	if s.Kind == "ip" && e.unhealthy() && !safeMethod(route.Method) {
		return e.deny(ctx, Result{}, apperr.CodeRateLimited, time.Minute, s.Kind)
	}
	over := math.IsNaN(estimate) || math.IsInf(estimate, 0) || estimate < 0 || estimate > MaxRequestCost
	if over {
		estimate = 0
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

// run evaluates every dimension and charges them all or none. A denied or uncharged evaluation reports the levels as they leaked.
func (e *Engine) run(s Subject, dims []dim, now time.Time, charge bool) (Result, apperr.Code, time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	bs, lv := make([]*bucket, len(dims)), make([]float64, len(dims))
	var code apperr.Code
	var retry time.Duration
	for i, d := range dims {
		if bs[i] = e.getLocked(d.key, d.cap, now); bs[i] == nil {
			return Result{}, apperr.CodeRateLimited, time.Minute
		}
		lv[i] = bs[i].leaked(now, d.cap)
		if t := lv[i] + d.cost; charge && d.enforce && t > d.cap && code == "" {
			code, retry = apperr.CodeRateLimited, retryAfter(t-d.cap, d.cap)
			if d.key.Dim == "complexity" {
				code = apperr.CodeCostExceeded
			}
		}
	}
	res := Result{}
	for i, d := range dims {
		if charge && code == "" {
			lv[i] += d.cost
			bs[i].level, bs[i].at, bs[i].cap = lv[i], now, d.cap
			if bs[i].persisted {
				bs[i].pending += d.cost
			}
		}
		fill(&res, d, lv[i], now)
	}
	if e.since++; e.since >= e.cfg.FlushAfter {
		e.since = 0
		select {
		case e.kick <- struct{}{}:
		default:
		}
	}
	return res, code, retry
}

func fill(r *Result, d dim, level float64, now time.Time) {
	lim, rem, rst := int64(d.cap), int64(math.Max(0, math.Floor(d.cap-level))), resetMS(now, level, d.cap)
	switch {
	case d.key.Dim == "requests" && d.key.Kind != KindAggregate:
		r.RequestsLimit, r.RequestsRemaining, r.RequestsResetMS = lim, rem, rst
	case d.key.Dim == "complexity":
		r.ComplexityLimit, r.ComplexityRemaining, r.ComplexityResetMS = lim, rem, rst
	case strings.HasPrefix(d.key.Dim, "endpoint:"):
		r.Endpoint = &EndpointResult{Limit: lim, Remaining: rem, ResetMS: rst}
	}
}

func safeMethod(m string) bool { return m == "GET" || m == "HEAD" || m == "OPTIONS" }

func (e *Engine) unhealthy() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.failAt.IsZero()
}

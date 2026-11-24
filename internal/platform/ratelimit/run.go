package ratelimit

import (
	"math"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// run evaluates every dimension and charges them all or none; the retry delay is the longest of every exhausted dimension (M02). A denied or uncharged evaluation reports the levels as they leaked.
func (e *Engine) run(s Subject, dims []dim, now time.Time, charge bool) (Result, apperr.Code, time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, d := range dims {
		e.pinned[d.key.local()] = true
	}
	defer clear(e.pinned)
	bs, lv := make([]*bucket, len(dims)), make([]float64, len(dims))
	var code apperr.Code
	var retry time.Duration
	for i, d := range dims {
		if bs[i] = e.getLocked(d.key, d.cap, now); bs[i] == nil {
			return Result{}, apperr.CodeRateLimited, time.Minute
		}
		lv[i] = bs[i].leaked(now, d.cap)
		if t := lv[i] + d.cost; charge && d.enforce && t > d.cap {
			code, retry = apperr.CodeRateLimited, max(retry, retryAfter(t-d.cap, d.cap))
		}
	}
	res := Result{}
	persisted := false
	for i, d := range dims {
		if charge && code == "" {
			persisted = persisted || bs[i].persisted
			lv[i] += d.cost
			bs[i].level, bs[i].cap = lv[i], d.cap
			bs[i].advance(now)
			if bs[i].persisted {
				bs[i].pending += d.cost
			}
		}
		bs[i].touched = true
		fill(&res, d, lv[i], now)
	}
	if persisted {
		e.unsent++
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
	case strings.HasPrefix(d.key.Dim, "requests") && d.key.Kind != KindAggregate:
		if r.RequestsLimit == 0 || rem < r.RequestsRemaining {
			r.RequestsLimit, r.RequestsRemaining, r.RequestsResetMS = lim, rem, rst
		}
	case strings.HasPrefix(d.key.Dim, "complexity"):
		if r.ComplexityLimit == 0 || rem < r.ComplexityRemaining {
			r.ComplexityLimit, r.ComplexityRemaining, r.ComplexityResetMS = lim, rem, rst
		}
	case strings.HasPrefix(d.key.Dim, "endpoint:"):
		r.Endpoint = &EndpointResult{Limit: lim, Remaining: rem, ResetMS: rst}
	}
}

func (e *Engine) unhealthy() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.failAt.IsZero()
}
